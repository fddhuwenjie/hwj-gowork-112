package service

import (
	"context"
	"database/sql"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// WindowService 负责运营计划（运行窗口）的创建、开窗与关窗。
// 窗口创建时冻结线路区段、风雪等级、载荷规则与设备状态快照。
type WindowService struct {
	deps   Deps
	permit *PermitService
}

// PlanWindow 制定运营计划并冻结环境快照。
func (s *WindowService) PlanWindow(ctx context.Context, actor, lineID string, start, end time.Time) (*domain.Window, error) {
	line, err := mustLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, err
	}
	if line.Status != domain.LineActive {
		return nil, apperr.StateConflictf("线路 %s 当前状态为 %s，仅运营中线路可制定运营计划", lineID, line.Status)
	}
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return nil, apperr.Validation("窗口计划起止时间非法")
	}
	rule, err := repo.Rules.EnabledForLine(ctx, s.deps.DB, lineID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.RuleViolation("制定运营计划前必须先启用风雪规则版本")
		}
		return nil, apperr.Internal(err)
	}
	sections, err := repo.Sections.ListByLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(sections) == 0 {
		return nil, apperr.RuleViolation("线路尚未建立支架拓扑，不能制定运营计划")
	}
	stations, err := repo.Stations.ListByLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(stations) == 0 {
		return nil, apperr.RuleViolation("线路尚未登记驱动站，不能制定运营计划")
	}
	overlap, err := repo.Windows.HasOpenOrPlannedOverlap(ctx, s.deps.DB, lineID, start, end)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if overlap {
		return nil, apperr.StateConflict("该时段已存在计划或运营中的运行窗口")
	}
	now := s.deps.Clock.Now()
	w := domain.Window{
		ID: domain.NewID("win", now), LineID: lineID,
		PlannedStart: start.UTC(), PlannedEnd: end.UTC(),
		Status:   domain.WindowPlanned,
		Snapshot: domain.FreezeSnapshot(lineID, now, rule, sections, stations),
		Version:  1, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Windows.Insert(ctx, s.deps.DB, w); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "window", w.ID, "plan", map[string]any{
		"line_id": lineID, "rule_version": rule.VersionNo,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	return &w, nil
}

// OpenWindow 开窗运营。校验：状态机、活动封锁、活动工单（检修封锁不得与运营窗口冲突）、
// 冻结快照中的设备状态、气象锚点连续性，以及异常关闭后的有效复开许可。
func (s *WindowService) OpenWindow(ctx context.Context, actor, id string, version int) (*domain.Window, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	w, err := repo.Windows.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("运行窗口 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	if err := domain.CheckWindowTransition(id, w.Status, domain.WindowOpen); err != nil {
		return nil, err
	}
	if _, err := repo.Shutdowns.ActiveLockoutForLine(ctx, s.deps.DB, w.LineID); err == nil {
		return nil, apperr.StateConflict("线路存在活动停运封锁，禁止开窗")
	} else if !repo.IsNoRows(err) {
		return nil, apperr.Internal(err)
	}
	orders, err := repo.WorkOrders.OpenOrdersForLine(ctx, s.deps.DB, w.LineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(orders) > 0 {
		return nil, apperr.StateConflict("线路存在未完成检修工单，检修封锁期间禁止开窗")
	}
	currentStations, err := repo.Stations.ListByLine(ctx, s.deps.DB, w.LineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	w.Snapshot.CurrentStations = currentStations
	if !w.Snapshot.AllDevicesNormal() {
		return nil, apperr.RuleViolation("窗口冻结快照中存在非正常设备状态，禁止开窗")
	}
	now := s.deps.Clock.Now()
	// 气象锚点校验：开窗时刻前 maxGap 内必须存在有效观测。
	times, err := repo.Observations.TimesInRange(ctx, s.deps.DB, w.LineID, now)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if len(times) == 0 || now.Sub(times[len(times)-1]) > s.deps.Cfg.ObsMaxGap {
		return nil, apperr.RuleViolation("开窗前缺少连续有效的风速与能见度观测锚点")
	}
	// 异常关闭后的复开校验：必须存在晚于最近异常关闭且未到期的已签发许可。
	if err := s.requirePermitAfterAbnormal(ctx, w.LineID, now); err != nil {
		return nil, err
	}
	w.Status = domain.WindowOpen
	w.OpenedAt = &now
	w.UpdatedAt = now
	n, err := repo.Windows.UpdateStatus(ctx, s.deps.DB, w, version)
	if err := affectedOrVersionConflict("运行窗口", id, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "window", id, "open", nil); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Windows.Get(ctx, s.deps.DB, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// requirePermitAfterAbnormal 若线路存在异常关闭窗口，则要求其关闭时间之后
// 存在已签发且未到期的复开许可，否则禁止再次开窗。
func (s *WindowService) requirePermitAfterAbnormal(ctx context.Context, lineID string, now time.Time) error {
	ab, err := repo.Windows.LastAbnormalClosed(ctx, s.deps.DB, lineID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil
		}
		return apperr.Internal(err)
	}
	permit, err := repo.Permits.LatestIssuedForLine(ctx, s.deps.DB, lineID)
	if err != nil {
		if repo.IsNoRows(err) {
			return apperr.RuleViolation("线路存在异常关闭记录，复开前必须取得有效复开许可")
		}
		return apperr.Internal(err)
	}
	if permit.IssuedAt == nil || ab.ClosedAt == nil || !permit.IssuedAt.After(*ab.ClosedAt) {
		return apperr.RuleViolation("复开许可签发时间早于最近一次异常关闭，须重新申请复开许可")
	}
	if permit.ExpiresAt != nil && !permit.ExpiresAt.After(now) {
		return apperr.RuleViolation("复开许可已到期，须重新申请复开许可")
	}
	return nil
}

// CloseWindow 关窗。校验窗口内风速与能见度观测连续性：
// 连续有效则正常关闭；否则异常关闭并标记线路必须关联复检。
// 整个判定与写库处于同一事务，保证状态一致。
func (s *WindowService) CloseWindow(ctx context.Context, actor, id string, version int, reason string) (*domain.Window, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	w, err := repo.Windows.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("运行窗口 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	if w.Status != domain.WindowOpen {
		return nil, apperr.StateConflictf("运行窗口 %s 当前状态为 %s，仅运营中窗口可关闭", id, w.Status)
	}
	now := s.deps.Clock.Now()
	times, err := repo.Observations.TimesInRange(ctx, s.deps.DB, w.LineID, now)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	report := domain.CheckContinuity(times, *w.OpenedAt, now, s.deps.Cfg.ObsMaxGap)
	w.ClosedAt = &now
	w.UpdatedAt = now
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if report.OK {
		w.Status = domain.WindowClosed
		if reason == "" {
			reason = "计划关闭"
		}
		w.CloseReason = reason
	} else {
		w.Status = domain.WindowAbnormalClosed
		w.CloseReason = "气象数据连续性校验失败: " + report.Reason
	}
	if err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		n, err := repo.Windows.UpdateStatus(ctx, tx, w, version)
		if err := affectedOrVersionConflict("运行窗口", id, n, err); err != nil {
			return err
		}
		if !report.OK {
			if err := repo.Lines.SetRecheckRequired(ctx, tx, w.LineID, true, now); err != nil {
				return apperr.Internal(err)
			}
		}
		return rec.Record(ctx, tx, "window", id, "close:"+string(w.Status), map[string]any{
			"continuity_ok": report.OK, "reason": w.CloseReason,
		})
	}); err != nil {
		return nil, err
	}
	updated, err := repo.Windows.Get(ctx, s.deps.DB, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// GetWindow 查询窗口详情（含冻结快照）。
func (s *WindowService) GetWindow(ctx context.Context, id string) (*domain.Window, error) {
	w, err := repo.Windows.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("运行窗口 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	return &w, nil
}

// ListWindows 稳定分页查询线路窗口。
func (s *WindowService) ListWindows(ctx context.Context, lineID, cursor string, limit int, status string) (repo.Page[domain.Window], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.Window]{}, err
	}
	page, err := repo.Windows.ListPage(ctx, s.deps.DB, lineID, cursor, limit, status)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

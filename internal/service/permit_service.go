package service

import (
	"context"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// PermitService 负责复开条件评估、复开复核与运营许可签发。
type PermitService struct {
	deps Deps
}

// EvaluateConditions 在给定连接（可为事务）上评估线路当前复开条件，
// 并生成中文缺口列表。该函数是复开复核、许可生成与缺口查询的唯一入口。
func (s *PermitService) EvaluateConditions(ctx context.Context, q sqlite.Querier, lineID string, now time.Time) (domain.PermitConditions, error) {
	cond := domain.PermitConditions{EvaluatedAt: now.UTC()}
	line, err := mustLine(ctx, q, lineID)
	if err != nil {
		return cond, err
	}
	// 条件一：无活动停运封锁。
	if _, err := repo.Shutdowns.ActiveLockoutForLine(ctx, q, lineID); err == nil {
		cond.LockoutClear = false
	} else if repo.IsNoRows(err) {
		cond.LockoutClear = true
	} else {
		return cond, apperr.Internal(err)
	}
	// 条件二：无未完成检修工单。
	orders, err := repo.WorkOrders.OpenOrdersForLine(ctx, q, lineID)
	if err != nil {
		return cond, apperr.Internal(err)
	}
	cond.WorkOrdersClear = len(orders) == 0
	// 条件三：最新巡检轮次已封存。
	if round, err := repo.Inspections.LatestRoundForLine(ctx, q, lineID); err == nil {
		cond.InspectionSealed = round.Status == domain.RoundSealed
	} else if repo.IsNoRows(err) {
		cond.InspectionSealed = false
	} else {
		return cond, apperr.Internal(err)
	}
	// 条件四：异常关闭后的关联复检已消解。
	cond.RecheckSatisfied = line.RecheckRequired == 0
	// 条件五：载荷试验通过且达到启用规则规定的载荷上限。
	if rule, err := repo.Rules.EnabledForLine(ctx, q, lineID); err == nil {
		if test, err := repo.LoadTests.LatestForLine(ctx, q, lineID); err == nil {
			cond.LoadTestPassed = test.Result == domain.TestPass && test.LoadPct >= rule.MaxLoadPct
		} else if repo.IsNoRows(err) {
			cond.LoadTestPassed = false
		} else {
			return cond, apperr.Internal(err)
		}
	}
	// 条件六：生效救援预案已完成资源确认。
	if plan, err := repo.Rescues.ActivePlanForLine(ctx, q, lineID); err == nil {
		if conf, err := repo.Rescues.LatestConfirmationForLine(ctx, q, lineID); err == nil {
			cond.RescueConfirmed = conf.PlanID == plan.ID
		} else if repo.IsNoRows(err) {
			cond.RescueConfirmed = false
		} else {
			return cond, apperr.Internal(err)
		}
	}
	domain.BuildGaps(&cond)
	return cond, nil
}

// ReviewPermit 复开复核：重新评估条件并固化到许可快照，使用乐观锁。
// 复核只更新待复核许可；已签发许可的结论不再改变。
func (s *PermitService) ReviewPermit(ctx context.Context, actor, permitID string, version int) (*domain.Permit, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	permit, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("复开许可 %s 不存在", permitID)
		}
		return nil, apperr.Internal(err)
	}
	if permit.Status != domain.PermitPending {
		return nil, apperr.StateConflictf("复开许可 %s 当前状态为 %s，仅待复核许可可复核", permitID, permit.Status)
	}
	now := s.deps.Clock.Now()
	cond, err := s.EvaluateConditions(ctx, s.deps.DB, permit.LineID, now)
	if err != nil {
		return nil, err
	}
	permit.Conditions = cond
	permit.UpdatedAt = now
	if round, err := repo.Inspections.LatestSealedRoundForLine(ctx, s.deps.DB, permit.LineID); err == nil {
		permit.RoundID = round.ID
	} else if !repo.IsNoRows(err) {
		return nil, apperr.Internal(err)
	}
	if conf, err := repo.Rescues.LatestConfirmationForLine(ctx, s.deps.DB, permit.LineID); err == nil {
		permit.ConfirmationID = conf.ID
	} else if !repo.IsNoRows(err) {
		return nil, apperr.Internal(err)
	}
	n, err := repo.Permits.Update(ctx, s.deps.DB, permit, version)
	if err := affectedOrVersionConflict("复开许可", permitID, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "permit", permitID, "review", map[string]any{
		"all_met": cond.AllMet(), "gaps": cond.Gaps,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// IssuePermit 签发运营许可（复开许可）。
// 签发时刻重新评估条件，全部满足才允许签发；签发后结论固化，
// 后续迟到的气象数据不得改变该结论。
func (s *PermitService) IssuePermit(ctx context.Context, actor, permitID string, version int) (*domain.Permit, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	permit, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("复开许可 %s 不存在", permitID)
		}
		return nil, apperr.Internal(err)
	}
	if err := domain.CheckPermitTransition(permitID, permit.Status, domain.PermitIssued); err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now()
	cond, err := s.EvaluateConditions(ctx, s.deps.DB, permit.LineID, now)
	if err != nil {
		return nil, err
	}
	if !cond.AllMet() {
		return nil, apperr.RuleViolation("复开条件未全部满足，禁止签发许可").
			With("gaps", cond.Gaps)
	}
	expires := now.Add(s.deps.Cfg.PermitTTL)
	permit.Conditions = cond
	permit.Status = domain.PermitIssued
	permit.IssuedAt = &now
	permit.ExpiresAt = &expires
	permit.UpdatedAt = now
	n, err := repo.Permits.Update(ctx, s.deps.DB, permit, version)
	if err := affectedOrVersionConflict("复开许可", permitID, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "permit", permitID, "issue", map[string]any{
		"expires_at": expires,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// RejectPermit 驳回待复核许可。
func (s *PermitService) RejectPermit(ctx context.Context, actor, permitID string, version int, reason string) (*domain.Permit, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	permit, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("复开许可 %s 不存在", permitID)
		}
		return nil, apperr.Internal(err)
	}
	if err := domain.CheckPermitTransition(permitID, permit.Status, domain.PermitRejected); err != nil {
		return nil, err
	}
	permit.Status = domain.PermitRejected
	permit.UpdatedAt = s.deps.Clock.Now()
	n, err := repo.Permits.Update(ctx, s.deps.DB, permit, version)
	if err := affectedOrVersionConflict("复开许可", permitID, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "permit", permitID, "reject", map[string]any{"reason": reason}); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// GetPermit 查询许可详情（含条件快照）。
func (s *PermitService) GetPermit(ctx context.Context, permitID string) (*domain.Permit, error) {
	permit, err := repo.Permits.Get(ctx, s.deps.DB, permitID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("复开许可 %s 不存在", permitID)
		}
		return nil, apperr.Internal(err)
	}
	return &permit, nil
}

// ListPermits 稳定分页查询线路许可。
func (s *PermitService) ListPermits(ctx context.Context, lineID, cursor string, limit int, status string) (repo.Page[domain.Permit], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.Permit]{}, err
	}
	page, err := repo.Permits.ListPage(ctx, s.deps.DB, lineID, cursor, limit, status)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

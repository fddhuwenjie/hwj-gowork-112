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

// InspectionService 负责钢索巡检轮次、分区巡检记录与封存。
// 封存与异常生成处于同一真实事务：任一步失败整体回滚，轮次保持未封存。
type InspectionService struct {
	deps Deps
}

// CreateRound 建立巡检轮次。
// 业务规则：线路存在未消解的异常关闭（recheck_required=1）时，
// 只允许建立关联复检轮次，且必须引用一个已封存的轮次作为关联轮次。
func (s *InspectionService) CreateRound(ctx context.Context, actor, lineID string, kind domain.RoundKind, linkedRoundID string) (*domain.InspectionRound, error) {
	line, err := mustLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, err
	}
	if kind != domain.RoundRoutine && kind != domain.RoundRecheck {
		return nil, apperr.Validation("巡检轮次类型必须为 routine 或 recheck")
	}
	if line.RecheckRequired == 1 && kind != domain.RoundRecheck {
		return nil, apperr.RuleViolation("线路存在异常关闭记录，复开前只能建立关联复检轮次")
	}
	if kind == domain.RoundRecheck {
		if linkedRoundID != "" {
			linked, err := repo.Inspections.GetRound(ctx, s.deps.DB, linkedRoundID)
			if err != nil {
				if repo.IsNoRows(err) {
					return nil, apperr.NotFoundf("关联轮次 %s 不存在", linkedRoundID)
				}
				return nil, apperr.Internal(err)
			}
			if linked.LineID != lineID {
				return nil, apperr.Validation("关联轮次必须属于同一线路")
			}
			if linked.Status != domain.RoundSealed {
				return nil, apperr.RuleViolation("关联轮次必须已封存")
			}
		} else {
			// 线路尚无任何已封存轮次时，允许建立无关联的首个复检轮次；
			// 已存在已封存轮次时必须显式关联。
			if _, err := repo.Inspections.LatestSealedRoundForLine(ctx, s.deps.DB, lineID); err == nil {
				return nil, apperr.Validation("已存在已封存轮次，复检轮次必须引用 linked_round_id")
			} else if !repo.IsNoRows(err) {
				return nil, apperr.Internal(err)
			}
		}
	}
	if latest, err := repo.Inspections.LatestRoundForLine(ctx, s.deps.DB, lineID); err == nil {
		if latest.Status == domain.RoundOpen {
			return nil, apperr.StateConflict("线路存在未封存巡检轮次，请先封存再建立新轮次")
		}
	} else if !repo.IsNoRows(err) {
		return nil, apperr.Internal(err)
	}
	now := s.deps.Clock.Now()
	round := domain.InspectionRound{
		ID: domain.NewID("rnd", now), LineID: lineID, Kind: kind,
		LinkedRoundID: linkedRoundID, Status: domain.RoundOpen,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Inspections.InsertRound(ctx, s.deps.DB, round); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "inspection_round", round.ID, "create", map[string]any{
		"kind": kind, "linked_round_id": linkedRoundID,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	return &round, nil
}

// AddEntry 为轮次录入单个区段的巡检记录，(轮次, 区段) 唯一。
func (s *InspectionService) AddEntry(ctx context.Context, actor, roundID, sectionID string, result domain.EntryResult, note string) (*domain.InspectionEntry, error) {
	round, err := repo.Inspections.GetRound(ctx, s.deps.DB, roundID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("巡检轮次 %s 不存在", roundID)
		}
		return nil, apperr.Internal(err)
	}
	if round.Status != domain.RoundOpen {
		return nil, apperr.StateConflict("轮次已封存，禁止再录入巡检记录")
	}
	if result != domain.EntryPass && result != domain.EntryAnomaly {
		return nil, apperr.Validation("巡检结论必须为 pass 或 anomaly")
	}
	sec, err := repo.Sections.Get(ctx, s.deps.DB, sectionID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("区段 %s 不存在", sectionID)
		}
		return nil, apperr.Internal(err)
	}
	if sec.LineID != round.LineID {
		return nil, apperr.Validation("巡检区段必须属于轮次所在线路")
	}
	now := s.deps.Clock.Now()
	entry := domain.InspectionEntry{
		ID: domain.NewID("ent", now), RoundID: roundID, SectionID: sectionID,
		Result: result, Note: note, CreatedAt: now,
	}
	if err := repo.Inspections.InsertEntry(ctx, s.deps.DB, entry); err != nil {
		return nil, apperr.StateConflictf("区段 %s 在本轮次已存在巡检记录", sectionID)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "inspection_entry", entry.ID, "add", map[string]any{
		"round_id": roundID, "result": result,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	return &entry, nil
}

// SealResult 为封存结果，包含生成的异常与联动工单。
type SealResult struct {
	Round      domain.InspectionRound `json:"round"`
	Anomalies  []domain.Anomaly       `json:"anomalies"`
	WorkOrders []domain.WorkOrder     `json:"work_orders"`
}

// SealRound 封存巡检轮次（真实事务）：
//  1. 乐观锁将轮次置为已封存；
//  2. 校验分区巡检覆盖：线路全部区段均须有巡检记录，缺一则返回错误并整体回滚；
//  3. 为异常记录生成异常档案，高危异常（区段基础风险 >= 4）自动生成处置工单；
//  4. 关联复检轮次封存后清除线路“必须复检”标记。
func (s *InspectionService) SealRound(ctx context.Context, actor, roundID string, version int) (*SealResult, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	round, err := repo.Inspections.GetRound(ctx, s.deps.DB, roundID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("巡检轮次 %s 不存在", roundID)
		}
		return nil, apperr.Internal(err)
	}
	if err := domain.CheckRoundTransition(roundID, round.Status, domain.RoundSealed); err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now()
	result := &SealResult{Anomalies: []domain.Anomaly{}, WorkOrders: []domain.WorkOrder{}}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		// 先执行封存写入，再进行覆盖校验：校验失败时事务回滚，轮次恢复未封存。
		n, err := repo.Inspections.SealRound(ctx, tx, roundID, version, now)
		if err := affectedOrVersionConflict("巡检轮次", roundID, n, err); err != nil {
			return err
		}
		sections, err := repo.Sections.ListByLine(ctx, tx, round.LineID)
		if err != nil {
			return apperr.Internal(err)
		}
		entries, err := repo.Inspections.EntriesForRound(ctx, tx, roundID)
		if err != nil {
			return apperr.Internal(err)
		}
		covered := map[string]domain.InspectionEntry{}
		for _, e := range entries {
			covered[e.SectionID] = e
		}
		missing := []string{}
		riskBySection := map[string]int{}
		for _, sec := range sections {
			riskBySection[sec.ID] = sec.BaseRisk
			if _, ok := covered[sec.ID]; !ok {
				missing = append(missing, sec.ID)
			}
		}
		if len(missing) > 0 {
			return apperr.RuleViolationf("分区巡检未全覆盖，缺少区段: %v", missing).
				With("missing_sections", missing)
		}
		// 异常生成：每条 anomaly 记录生成异常档案；高危异常自动启用处置工单。
		for _, e := range entries {
			if e.Result != domain.EntryAnomaly {
				continue
			}
			severity := "medium"
			if riskBySection[e.SectionID] >= 4 {
				severity = "high"
			}
			anomaly := domain.Anomaly{
				ID: domain.NewID("ano", now), RoundID: roundID, LineID: round.LineID,
				SectionID: e.SectionID, Severity: severity, CreatedAt: now,
			}
			if severity == "high" {
				order := domain.WorkOrder{
					ID: domain.NewID("wo", now), LineID: round.LineID,
					Title:      "巡检异常处置（区段 " + e.SectionID + "）",
					SectionIDs: []string{e.SectionID}, Crew: "巡检抢修组",
					Status: domain.OrderIsolated, DeadlineAt: now.Add(48 * time.Hour),
					Version: 1, CreatedAt: now, UpdatedAt: now,
				}
				if err := repo.WorkOrders.Insert(ctx, tx, order); err != nil {
					return apperr.Internal(err)
				}
				anomaly.WorkOrderID = order.ID
				result.WorkOrders = append(result.WorkOrders, order)
			}
			if err := repo.Inspections.InsertAnomaly(ctx, tx, anomaly); err != nil {
				return apperr.Internal(err)
			}
			result.Anomalies = append(result.Anomalies, anomaly)
		}
		// 关联复检封存后消解异常关闭标记。
		if round.Kind == domain.RoundRecheck {
			if err := repo.Lines.SetRecheckRequired(ctx, tx, round.LineID, false, now); err != nil {
				return apperr.Internal(err)
			}
		}
		return rec.Record(ctx, tx, "inspection_round", roundID, "seal", map[string]any{
			"entries": len(entries), "anomalies": len(result.Anomalies),
		})
	}); err != nil {
		return nil, err
	}
	sealed, err := repo.Inspections.GetRound(ctx, s.deps.DB, roundID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	result.Round = sealed
	return result, nil
}

// GetRound 查询轮次及其全部巡检记录。
func (s *InspectionService) GetRound(ctx context.Context, roundID string) (*domain.InspectionRound, []domain.InspectionEntry, error) {
	round, err := repo.Inspections.GetRound(ctx, s.deps.DB, roundID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, nil, apperr.NotFoundf("巡检轮次 %s 不存在", roundID)
		}
		return nil, nil, apperr.Internal(err)
	}
	entries, err := repo.Inspections.EntriesForRound(ctx, s.deps.DB, roundID)
	if err != nil {
		return nil, nil, apperr.Internal(err)
	}
	return &round, entries, nil
}

// ListRounds 稳定分页查询线路巡检轮次。
func (s *InspectionService) ListRounds(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.InspectionRound], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.InspectionRound]{}, err
	}
	page, err := repo.Inspections.ListRounds(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

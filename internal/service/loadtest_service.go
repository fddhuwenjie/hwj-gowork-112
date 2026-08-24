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

// LoadTestService 负责载荷试验登记。
// 试验通过与复开许可生成处于同一真实事务：任一步失败整体回滚。
type LoadTestService struct {
	deps   Deps
	permit *PermitService
}

// RecordLoadTestInput 为载荷试验入参。
type RecordLoadTestInput struct {
	WorkOrderID string            `json:"work_order_id"`
	LoadPct     float64           `json:"load_pct"`
	Result      domain.TestResult `json:"result"`
	TestedAt    time.Time         `json:"tested_at"`
}

// LoadTestResult 为试验登记结果。
type LoadTestResult struct {
	LoadTest domain.LoadTest `json:"load_test"`
	// Permit 仅在试验通过时于同事务生成（待复核状态）。
	Permit *domain.Permit `json:"permit,omitempty"`
}

// RecordLoadTest 登记载荷试验。
// 试验结论为通过时，在同一事务内评估复开条件并生成待复核许可；
// 任何校验或写库失败都会回滚试验记录本身。
func (s *LoadTestService) RecordLoadTest(ctx context.Context, actor, lineID string, in RecordLoadTestInput) (*LoadTestResult, error) {
	if in.LoadPct <= 0 || in.LoadPct > 150 {
		return nil, apperr.Validation("试验载荷百分比必须位于 (0,150] 区间")
	}
	if in.Result != domain.TestPass && in.Result != domain.TestFail {
		return nil, apperr.Validation("试验结论必须为 pass 或 fail")
	}
	now := s.deps.Clock.Now()
	testedAt := in.TestedAt
	if testedAt.IsZero() {
		testedAt = now
	}
	test := domain.LoadTest{
		ID: domain.NewID("lt", now), LineID: lineID, WorkOrderID: in.WorkOrderID,
		LoadPct: in.LoadPct, Result: in.Result, TestedAt: testedAt.UTC(), CreatedAt: now,
	}
	result := &LoadTestResult{LoadTest: test}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if in.WorkOrderID != "" {
		order, err := repo.WorkOrders.Get(ctx, s.deps.DB, in.WorkOrderID)
		if err != nil && !repo.IsNoRows(err) {
			return nil, apperr.Internal(err)
		}
		if err == nil && order.LineID != lineID {
			return nil, apperr.Validationf("关联工单 %s 不属于线路 %s", in.WorkOrderID, lineID)
		}
	}
	if err := repo.LoadTests.RecordInitial(ctx, s.deps.DB, test); err != nil {
		return nil, apperr.Internal(err)
	}
	err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		if _, err := mustLine(ctx, tx, lineID); err != nil {
			return err
		}
		// 关联工单校验放在插入之前但同一事务内，失败时试验记录一并回滚。
		if in.WorkOrderID != "" {
			order, err := repo.WorkOrders.Get(ctx, tx, in.WorkOrderID)
			if err != nil {
				if repo.IsNoRows(err) {
					return apperr.Validationf("关联工单 %s 不存在", in.WorkOrderID)
				}
				return apperr.Internal(err)
			}
			if order.LineID != lineID {
				return apperr.Validationf("关联工单 %s 不属于线路 %s", in.WorkOrderID, lineID)
			}
		}
		if in.Result == domain.TestPass {
			conditions, err := s.permit.EvaluateConditions(ctx, tx, lineID, now)
			if err != nil {
				return err
			}
			permit := domain.Permit{
				ID: domain.NewID("pmt", now), LineID: lineID, LoadTestID: test.ID,
				Status: domain.PermitPending, Conditions: conditions,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if round, err := repo.Inspections.LatestSealedRoundForLine(ctx, tx, lineID); err == nil {
				permit.RoundID = round.ID
			} else if !repo.IsNoRows(err) {
				return apperr.Internal(err)
			}
			if conf, err := repo.Rescues.LatestConfirmationForLine(ctx, tx, lineID); err == nil {
				permit.ConfirmationID = conf.ID
			} else if !repo.IsNoRows(err) {
				return apperr.Internal(err)
			}
			if err := repo.Permits.Insert(ctx, tx, permit); err != nil {
				return apperr.Internal(err)
			}
			result.Permit = &permit
			if err := rec.Record(ctx, tx, "permit", permit.ID, "create", map[string]any{
				"load_test_id": test.ID, "all_met": conditions.AllMet(),
			}); err != nil {
				return err
			}
		}
		return rec.Record(ctx, tx, "load_test", test.ID, "record", map[string]any{
			"result": in.Result, "load_pct": in.LoadPct,
		})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListLoadTests 稳定分页查询线路载荷试验。
func (s *LoadTestService) ListLoadTests(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.LoadTest], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.LoadTest]{}, err
	}
	page, err := repo.LoadTests.ListPage(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

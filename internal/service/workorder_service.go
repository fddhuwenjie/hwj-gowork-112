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

// WorkOrderService 负责检修工单的创建、开工与完工。
// 检修封锁不得与运营窗口冲突：创建与开工均校验线路无运营中窗口。
type WorkOrderService struct {
	deps Deps
}

// CreateWorkOrderInput 为检修工单入参。
type CreateWorkOrderInput struct {
	Title      string    `json:"title"`
	SectionIDs []string  `json:"section_ids"`
	Crew       string    `json:"crew"`
	DeadlineAt time.Time `json:"deadline_at"`
}

// CreateWorkOrder 创建检修工单并将覆盖区段置为隔离状态（同一事务）。
func (s *WorkOrderService) CreateWorkOrder(ctx context.Context, actor, lineID string, in CreateWorkOrderInput) (*domain.WorkOrder, error) {
	if in.Title == "" || in.Crew == "" {
		return nil, apperr.Validation("工单标题与检修班组不能为空")
	}
	if len(in.SectionIDs) == 0 {
		return nil, apperr.Validation("工单必须覆盖至少一个支架区段")
	}
	now := s.deps.Clock.Now()
	if in.DeadlineAt.IsZero() || !in.DeadlineAt.After(now) {
		return nil, apperr.Validation("工单截止时间必须晚于当前时间")
	}
	var order domain.WorkOrder
	rec := audit.NewRecorder(s.deps.Clock, actor)
	err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		if _, err := mustLine(ctx, tx, lineID); err != nil {
			return err
		}
		// 检修封锁不得与运营窗口冲突。
		if _, err := repo.Windows.OpenForLine(ctx, tx, lineID); err == nil {
			return apperr.StateConflict("线路存在运营中窗口，检修封锁与运营窗口冲突，禁止创建工单")
		} else if !repo.IsNoRows(err) {
			return apperr.Internal(err)
		}
		nowStr := repo.FmtTime(now)
		for _, secID := range in.SectionIDs {
			sec, err := repo.Sections.Get(ctx, tx, secID)
			if err != nil {
				if repo.IsNoRows(err) {
					return apperr.Validationf("区段 %s 不存在", secID)
				}
				return apperr.Internal(err)
			}
			if sec.LineID != lineID {
				return apperr.Validationf("区段 %s 不属于线路 %s", secID, lineID)
			}
			if sec.Status == domain.SectionDecommission {
				return apperr.StateConflictf("区段 %s 已退役，不能纳入检修工单", secID)
			}
			if err := repo.Sections.SetStatus(ctx, tx, secID, domain.SectionIsolated, nowStr); err != nil {
				return apperr.Internal(err)
			}
		}
		order = domain.WorkOrder{
			ID: domain.NewID("wo", now), LineID: lineID, Title: in.Title,
			SectionIDs: in.SectionIDs, Crew: in.Crew, Status: domain.OrderIsolated,
			DeadlineAt: in.DeadlineAt.UTC(), Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := repo.WorkOrders.Insert(ctx, tx, order); err != nil {
			return apperr.Internal(err)
		}
		return rec.Record(ctx, tx, "work_order", order.ID, "create", map[string]any{
			"line_id": lineID, "crew": in.Crew, "sections": len(in.SectionIDs),
		})
	})
	if err != nil {
		return nil, err
	}
	return &order, nil
}

// StartWorkOrder 开工：隔离→检修中，使用乐观锁。
func (s *WorkOrderService) StartWorkOrder(ctx context.Context, actor, id string, version int) (*domain.WorkOrder, error) {
	return s.transition(ctx, actor, id, version, domain.OrderInProgress, "start")
}

// FinishWorkOrder 完工：隔离/检修中→已完成，覆盖区段恢复正常（同一事务）。
func (s *WorkOrderService) FinishWorkOrder(ctx context.Context, actor, id string, version int) (*domain.WorkOrder, error) {
	return s.transition(ctx, actor, id, version, domain.OrderDone, "finish")
}

// transition 为工单状态推进的公共实现。
func (s *WorkOrderService) transition(ctx context.Context, actor, id string, version int, to domain.WorkOrderStatus, action string) (*domain.WorkOrder, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	order, err := repo.WorkOrders.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("检修工单 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	if err := domain.CheckOrderTransition(id, order.Status, to); err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now()
	if to == domain.OrderInProgress {
		// 开工同样校验检修封锁不得与运营窗口冲突。
		if _, err := repo.Windows.OpenForLine(ctx, s.deps.DB, order.LineID); err == nil {
			return nil, apperr.StateConflict("线路存在运营中窗口，检修封锁与运营窗口冲突，禁止开工")
		} else if !repo.IsNoRows(err) {
			return nil, apperr.Internal(err)
		}
		order.StartedAt = &now
	}
	if to == domain.OrderDone {
		order.FinishedAt = &now
	}
	order.Status = to
	order.UpdatedAt = now
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		n, err := repo.WorkOrders.Update(ctx, tx, order, version)
		if err := affectedOrVersionConflict("检修工单", id, n, err); err != nil {
			return err
		}
		if to == domain.OrderDone {
			nowStr := repo.FmtTime(now)
			for _, secID := range order.SectionIDs {
				if err := repo.Sections.SetStatus(ctx, tx, secID, domain.SectionNormal, nowStr); err != nil {
					return apperr.Internal(err)
				}
			}
		}
		return rec.Record(ctx, tx, "work_order", id, action, map[string]any{"to": to})
	}); err != nil {
		return nil, err
	}
	updated, err := repo.WorkOrders.Get(ctx, s.deps.DB, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// GetWorkOrder 查询工单详情。
func (s *WorkOrderService) GetWorkOrder(ctx context.Context, id string) (*domain.WorkOrder, error) {
	order, err := repo.WorkOrders.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("检修工单 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	return &order, nil
}

// ListWorkOrders 稳定分页查询线路工单。
func (s *WorkOrderService) ListWorkOrders(ctx context.Context, lineID, cursor string, limit int, status string) (repo.Page[domain.WorkOrder], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.WorkOrder]{}, err
	}
	page, err := repo.WorkOrders.ListPage(ctx, s.deps.DB, lineID, cursor, limit, status)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

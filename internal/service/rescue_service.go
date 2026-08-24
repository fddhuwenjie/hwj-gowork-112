package service

import (
	"context"
	"database/sql"
	"strings"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// RescueService 负责救援预案与救援资源确认。
type RescueService struct {
	deps Deps
}

// CreatePlan 创建救援预案（草稿状态）。
func (s *RescueService) CreatePlan(ctx context.Context, actor, lineID, name string, resources []string) (*domain.RescuePlan, error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		return nil, apperr.Validation("预案名称不能为空")
	}
	if len(resources) == 0 {
		return nil, apperr.Validation("预案必须声明至少一项救援资源")
	}
	now := s.deps.Clock.Now()
	plan := domain.RescuePlan{
		ID: domain.NewID("plan", now), LineID: lineID, Name: name,
		Resources: resources, Status: domain.PlanDraft,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Rescues.InsertPlan(ctx, s.deps.DB, plan); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "rescue_plan", plan.ID, "create", plan); err != nil {
		return nil, apperr.Internal(err)
	}
	return &plan, nil
}

// ActivatePlan 生效救援预案：同一事务内停用同线路其它预案，乐观锁生效目标预案。
func (s *RescueService) ActivatePlan(ctx context.Context, actor, planID string, version int) (*domain.RescuePlan, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	plan, err := repo.Rescues.GetPlan(ctx, s.deps.DB, planID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("救援预案 %s 不存在", planID)
		}
		return nil, apperr.Internal(err)
	}
	if plan.Status == domain.PlanActive {
		return nil, apperr.StateConflict("预案已处于生效状态")
	}
	now := s.deps.Clock.Now()
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := repo.Rescues.DeactivateOthers(ctx, s.deps.DB, plan.LineID, planID, now); err != nil {
		return nil, apperr.Internal(err)
	}
	if err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		n, err := repo.Rescues.ActivatePlan(ctx, tx, planID, version, now)
		if err := affectedOrVersionConflict("救援预案", planID, n, err); err != nil {
			return err
		}
		return rec.Record(ctx, tx, "rescue_plan", planID, "activate", nil)
	}); err != nil {
		return nil, err
	}
	updated, err := repo.Rescues.GetPlan(ctx, s.deps.DB, planID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// ConfirmPlan 救援资源确认：仅允许对生效预案进行确认。
func (s *RescueService) ConfirmPlan(ctx context.Context, actor, planID, confirmedBy, note string) (*domain.RescueConfirmation, error) {
	if strings.TrimSpace(confirmedBy) == "" {
		return nil, apperr.Validation("确认人 confirmed_by 不能为空")
	}
	plan, err := repo.Rescues.GetPlan(ctx, s.deps.DB, planID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("救援预案 %s 不存在", planID)
		}
		return nil, apperr.Internal(err)
	}
	if plan.Status != domain.PlanActive {
		return nil, apperr.StateConflict("仅生效中的救援预案可以进行资源确认")
	}
	now := s.deps.Clock.Now()
	conf := domain.RescueConfirmation{
		ID: domain.NewID("cfm", now), PlanID: planID, LineID: plan.LineID,
		ConfirmedBy: confirmedBy, Note: note, CreatedAt: now,
	}
	if err := repo.Rescues.InsertConfirmation(ctx, s.deps.DB, conf); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "rescue_confirmation", conf.ID, "confirm", map[string]any{
		"plan_id": planID, "confirmed_by": confirmedBy,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	return &conf, nil
}

// ListPlans 稳定分页查询线路救援预案。
func (s *RescueService) ListPlans(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.RescuePlan], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.RescuePlan]{}, err
	}
	page, err := repo.Rescues.ListPlans(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// ListConfirmations 稳定分页查询线路救援确认记录。
func (s *RescueService) ListConfirmations(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.RescueConfirmation], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.RescueConfirmation]{}, err
	}
	page, err := repo.Rescues.ListConfirmations(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

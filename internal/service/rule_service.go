package service

import (
	"context"
	"database/sql"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// RuleService 负责风雪规则版本的创建与启用。
type RuleService struct {
	deps Deps
}

// CreateRuleInput 为规则版本入参。
type CreateRuleInput struct {
	WindWarnMs      float64 `json:"wind_warn_ms"`
	WindStopMs      float64 `json:"wind_stop_ms"`
	VisibilityWarnM float64 `json:"visibility_warn_m"`
	VisibilityStopM float64 `json:"visibility_stop_m"`
	SnowfallWarnCm  float64 `json:"snowfall_warn_cm"`
	SnowfallStopCm  float64 `json:"snowfall_stop_cm"`
	MaxLoadPct      float64 `json:"max_load_pct"`
}

// CreateRule 为线路创建新的风雪规则版本（草稿状态，版本号递增）。
func (s *RuleService) CreateRule(ctx context.Context, actor, lineID string, in CreateRuleInput) (*domain.RuleVersion, error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now()
	maxNo, err := repo.Rules.MaxVersionNo(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	rule := domain.RuleVersion{
		ID: domain.NewID("rule", now), LineID: lineID, VersionNo: maxNo + 1,
		WindWarnMs: in.WindWarnMs, WindStopMs: in.WindStopMs,
		VisibilityWarnM: in.VisibilityWarnM, VisibilityStopM: in.VisibilityStopM,
		SnowfallWarnCm: in.SnowfallWarnCm, SnowfallStopCm: in.SnowfallStopCm,
		MaxLoadPct: in.MaxLoadPct,
		Status:     domain.RuleDraft, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := domain.ValidateRuleThresholds(rule); err != nil {
		return nil, err
	}
	if err := repo.Rules.Insert(ctx, s.deps.DB, rule); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "rule", rule.ID, "create", rule); err != nil {
		return nil, apperr.Internal(err)
	}
	return &rule, nil
}

// EnableRule 启用规则版本：同一事务内停用线路其它规则，再以乐观锁启用目标规则。
// 每条线路任意时刻至多一个启用版本。
func (s *RuleService) EnableRule(ctx context.Context, actor, id string, version int) (*domain.RuleVersion, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	rule, err := repo.Rules.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("规则版本 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	now := s.deps.Clock.Now()
	nowStr := repo.FmtTime(now)
	disabled, err := repo.Rules.DisableAll(ctx, s.deps.DB, rule.LineID, nowStr)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if err := domain.CheckRuleTransition(id, rule.Status, domain.RuleEnabled); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		n, err := repo.Rules.Enable(ctx, tx, id, version, nowStr)
		if err := affectedOrVersionConflict("规则版本", id, n, err); err != nil {
			return err
		}
		return rec.Record(ctx, tx, "rule", id, "enable", map[string]any{
			"version_no": rule.VersionNo, "disabled_versions": disabled,
		})
	}); err != nil {
		return nil, err
	}
	updated, err := repo.Rules.Get(ctx, s.deps.DB, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// ListRules 稳定分页查询线路规则版本。
func (s *RuleService) ListRules(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.RuleVersion], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.RuleVersion]{}, err
	}
	page, err := repo.Rules.ListPage(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// EnabledRule 查询线路当前启用规则，不存在时返回业务错误。
func (s *RuleService) EnabledRule(ctx context.Context, lineID string) (*domain.RuleVersion, error) {
	rule, err := repo.Rules.EnabledForLine(ctx, s.deps.DB, lineID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.RuleViolationf("线路 %s 尚未启用任何风雪规则版本", lineID)
		}
		return nil, apperr.Internal(err)
	}
	return &rule, nil
}

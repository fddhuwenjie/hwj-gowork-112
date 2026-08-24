package service

import (
	"context"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
)

// WeatherService 负责风速、能见度与积雪观测的采集与迟到判定。
type WeatherService struct {
	deps Deps
}

// RecordObservationInput 为观测上报入参。
type RecordObservationInput struct {
	ObservedAt  time.Time `json:"observed_at"`
	WindMs      float64   `json:"wind_ms"`
	VisibilityM float64   `json:"visibility_m"`
	SnowfallCm  float64   `json:"snowfall_cm"`
	TempC       float64   `json:"temp_c"`
}

// RecordObservation 记录一次气象观测。
// 迟到判定：接收时间晚于观测时间超过阈值，或晚于线路复开决策水位线的数据
// 补录到达时，标记 late=true；迟到数据不参与连续恶化统计，
// 也不得改变已完成的复开结论（许可条件快照在评估时刻固化）。
func (s *WeatherService) RecordObservation(ctx context.Context, actor, lineID string, in RecordObservationInput) (*domain.Observation, error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return nil, err
	}
	if in.ObservedAt.IsZero() {
		return nil, apperr.Validation("观测时间 observed_at 不能为空")
	}
	now := s.deps.Clock.Now()
	if in.ObservedAt.After(now.Add(time.Minute)) {
		return nil, apperr.Validation("观测时间不能显著晚于当前时间")
	}
	if in.WindMs < 0 || in.SnowfallCm < 0 {
		return nil, apperr.Validation("风速与积雪不能为负数")
	}
	if in.VisibilityM <= 0 {
		return nil, apperr.Validation("能见度必须大于 0")
	}
	watermark, err := repo.Permits.LatestIssuedDecisionWatermarkForLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	late := domain.IsLateObservation(in.ObservedAt, now, s.deps.Cfg.ObsLateAfter, watermark)
	seq, err := repo.Observations.NextSeq(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	obs := domain.Observation{
		ID: domain.NewID("obs", now), LineID: lineID,
		ObservedAt: in.ObservedAt.UTC(), ReceivedAt: now,
		WindMs: in.WindMs, VisibilityM: in.VisibilityM, SnowfallCm: in.SnowfallCm,
		TempC: in.TempC, Late: late, Seq: seq, CreatedAt: now,
	}
	if err := repo.Observations.Insert(ctx, s.deps.DB, obs); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "observation", obs.ID, "record", map[string]any{
		"line_id": lineID, "late": late, "observed_at": obs.ObservedAt,
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	return &obs, nil
}

// ListObservations 稳定分页查询线路观测。
func (s *WeatherService) ListObservations(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.Observation], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.Observation]{}, err
	}
	page, err := repo.Observations.ListPage(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

package service

import (
	"context"
	"sort"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/repo"
)

// QueryService 提供跨实体分析查询：
// 风雪连续恶化线路、支架风险排序、检修资源冲突与复开条件缺口。
type QueryService struct {
	deps   Deps
	permit *PermitService
}

// WorseningLine 描述一条风雪连续恶化的线路。
type WorseningLine struct {
	LineID    string  `json:"line_id"`
	LineCode  string  `json:"line_code"`
	LineName  string  `json:"line_name"`
	Points    int     `json:"points"`
	WindStart float64 `json:"wind_start"`
	WindEnd   float64 `json:"wind_end"`
	SnowStart float64 `json:"snow_start"`
	SnowEnd   float64 `json:"snow_end"`
}

// WorseningLines 查询近 hours 小时内风速与积雪均严格连续上升（连续恶化）
// 且数据点不少于 minPoints 的运营中线路。迟到数据不参与统计。
func (s *QueryService) WorseningLines(ctx context.Context, hours, minPoints int) ([]WorseningLine, error) {
	if hours <= 0 || hours > 24*30 {
		return nil, apperr.Validation("hours 必须位于 1..720")
	}
	if minPoints < 2 || minPoints > 100 {
		return nil, apperr.Validation("min_points 必须位于 2..100")
	}
	lines, err := repo.Lines.ListActive(ctx, s.deps.DB)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	since := s.deps.Clock.Now().Add(-time.Duration(hours) * time.Hour)
	result := []WorseningLine{}
	for _, line := range lines {
		obs, err := repo.Observations.RecentForLine(ctx, s.deps.DB, line.ID, since)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		if len(obs) < minPoints {
			continue
		}
		worsening := true
		for i := 1; i < len(obs); i++ {
			if !(obs[i].WindMs > obs[i-1].WindMs && obs[i].SnowfallCm > obs[i-1].SnowfallCm) {
				worsening = false
				break
			}
		}
		if !worsening {
			continue
		}
		result = append(result, WorseningLine{
			LineID: line.ID, LineCode: line.Code, LineName: line.Name,
			Points:    len(obs),
			WindStart: obs[0].WindMs, WindEnd: obs[len(obs)-1].WindMs,
			SnowStart: obs[0].SnowfallCm, SnowEnd: obs[len(obs)-1].SnowfallCm,
		})
	}
	return result, nil
}

// SectionRiskItem 为支架风险排序条目。
type SectionRiskItem struct {
	SectionID    string `json:"section_id"`
	Seq          int    `json:"seq"`
	TowerFrom    string `json:"tower_from"`
	TowerTo      string `json:"tower_to"`
	BaseRisk     int    `json:"base_risk"`
	AnomalyCount int    `json:"anomaly_count"`
	OpenOrders   int    `json:"open_orders"`
	Score        int    `json:"score"`
}

// SectionRisk 支架风险排序：基础风险*10 + 异常数*20 + 活动工单数*5，降序输出。
func (s *QueryService) SectionRisk(ctx context.Context, lineID string) ([]SectionRiskItem, error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return nil, err
	}
	sections, err := repo.Sections.ListByLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	latestRound, err := repo.Inspections.LatestSealedRoundForLine(ctx, s.deps.DB, lineID)
	if err != nil && !repo.IsNoRows(err) {
		return nil, apperr.Internal(err)
	}
	latestRoundID := ""
	if err == nil {
		latestRoundID = latestRound.ID
	}
	anomalies, err := repo.Inspections.CountAnomaliesBySection(ctx, s.deps.DB, lineID, latestRoundID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	orders, err := repo.WorkOrders.OpenOrdersForLine(ctx, s.deps.DB, lineID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	openBySection := map[string]int{}
	for _, o := range orders {
		for _, secID := range o.SectionIDs {
			openBySection[secID]++
		}
	}
	items := make([]SectionRiskItem, 0, len(sections))
	for _, sec := range sections {
		item := SectionRiskItem{
			SectionID: sec.ID, Seq: sec.Seq, TowerFrom: sec.TowerFrom, TowerTo: sec.TowerTo,
			BaseRisk: sec.BaseRisk, AnomalyCount: anomalies[sec.ID],
			OpenOrders: openBySection[sec.ID],
		}
		item.Score = item.BaseRisk*10 + item.AnomalyCount*20 + item.OpenOrders*5
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		return items[i].SectionID < items[j].SectionID
	})
	return items, nil
}

// CrewConflicts 查询检修班组资源冲突。
func (s *QueryService) CrewConflicts(ctx context.Context) ([]repo.CrewConflict, error) {
	items, err := repo.Queries.CrewConflicts(ctx, s.deps.DB)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return items, nil
}

// ReopenGap 描述一条线路的复开条件缺口。
type ReopenGap struct {
	LineID     string                  `json:"line_id"`
	LineCode   string                  `json:"line_code"`
	LineName   string                  `json:"line_name"`
	Conditions domain.PermitConditions `json:"conditions"`
}

// ReopenGaps 查询复开条件缺口：列出全部未满足复开条件的运营中/暂停线路。
// lineID 非空时仅查询该线路。
func (s *QueryService) ReopenGaps(ctx context.Context, lineID string) ([]ReopenGap, error) {
	lines := []domain.Line{}
	if lineID != "" {
		line, err := mustLine(ctx, s.deps.DB, lineID)
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
	} else {
		active, err := repo.Lines.ListActive(ctx, s.deps.DB)
		if err != nil {
			return nil, apperr.Internal(err)
		}
		lines = append(lines, active...)
		page, err := repo.Lines.List(ctx, s.deps.DB, "", 1000, string(domain.LineSuspended))
		if err != nil {
			return nil, apperr.Internal(err)
		}
		lines = append(lines, page.Items...)
	}
	now := s.deps.Clock.Now()
	result := []ReopenGap{}
	for _, line := range lines {
		cond, err := s.permit.EvaluateConditions(ctx, s.deps.DB, line.ID, now)
		if err != nil {
			return nil, err
		}
		if cond.AllMet() {
			continue
		}
		result = append(result, ReopenGap{
			LineID: line.ID, LineCode: line.Code, LineName: line.Name, Conditions: cond,
		})
	}
	return result, nil
}

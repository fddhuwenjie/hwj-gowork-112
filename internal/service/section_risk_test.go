package service_test

import (
	"testing"

	"sudao/internal/domain"
	"sudao/internal/testutil"
)

// TestSectionRiskAccumulatesAnomaliesAcrossRounds 校验支架风险累计线路全部
// 已封存轮次的有效异常：同一区段连续两轮巡检均确认异常时，anomaly_count 应为 2，
// 分值应高于仅一轮时；旧轮次的异常不得被最新轮次覆盖。
func TestSectionRiskAccumulatesAnomaliesAcrossRounds(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	// 区段基础风险等级为 2，便于聚焦异常计数对分值的贡献（异常数*20）。
	line := env.NewLine("RW-R1")
	sections := env.AddSections(line.ID, 1)
	sec := sections[0]

	riskAfter := func(roundCount int) int {
		items, err := env.Svc.Query.SectionRisk(ctx, line.ID)
		if err != nil {
			t.Fatalf("第 %d 轮后查询支架风险失败: %v", roundCount, err)
		}
		if len(items) != 1 {
			t.Fatalf("应返回 1 个区段，实际 %d", len(items))
		}
		return items[0].Score
	}

	// 第一轮例行巡检：确认异常并封存。
	r1, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", r1.ID, sec.ID, domain.EntryAnomaly, "首轮异常"); err != nil {
		t.Fatalf("首轮录入巡检失败: %v", err)
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", r1.ID, r1.Version); err != nil {
		t.Fatalf("首轮封存失败: %v", err)
	}
	scoreAfterOne := riskAfter(1)
	items, err := env.Svc.Query.SectionRisk(ctx, line.ID)
	env.Must(err)
	if got := items[0].AnomalyCount; got != 1 {
		t.Fatalf("首轮封存后 anomaly_count 应为 1，实际 %d", got)
	}
	if got := items[0].Score; got != sec.BaseRisk*10+1*20+items[0].OpenOrders*5 {
		t.Fatalf("首轮分值计算错误，实际 %d", got)
	}

	// 第二轮例行巡检：同一区段再次确认异常并封存。
	r2, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", r2.ID, sec.ID, domain.EntryAnomaly, "二轮异常"); err != nil {
		t.Fatalf("二轮录入巡检失败: %v", err)
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", r2.ID, r2.Version); err != nil {
		t.Fatalf("二轮封存失败: %v", err)
	}

	// 关键校验：连续两轮确认异常后 anomaly_count 应累计为 2，分值高于单轮。
	items, err = env.Svc.Query.SectionRisk(ctx, line.ID)
	env.Must(err)
	if got := items[0].AnomalyCount; got != 2 {
		t.Fatalf("连续两轮确认异常后 anomaly_count 应累计为 2，实际 %d（疑似仅取最新轮次）", got)
	}
	scoreAfterTwo := items[0].Score
	if scoreAfterTwo <= scoreAfterOne {
		t.Fatalf("两轮异常分值 %d 应高于单轮分值 %d", scoreAfterTwo, scoreAfterOne)
	}
	if got := items[0].Score; got != sec.BaseRisk*10+2*20+items[0].OpenOrders*5 {
		t.Fatalf("两轮分值计算错误，实际 %d", got)
	}
}

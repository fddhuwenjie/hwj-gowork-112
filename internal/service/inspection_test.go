package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

// TestInspectionCoverageRequired 校验分区巡检未全覆盖时封存被拒绝并整体回滚。
func TestInspectionCoverageRequired(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-I1")
	sections := env.AddSections(line.ID, 3)

	round, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	// 仅录入 2/3 区段。
	for _, sec := range sections[:2] {
		if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", round.ID, sec.ID, domain.EntryPass, ""); err != nil {
			t.Fatalf("录入巡检失败: %v", err)
		}
	}
	_, err = env.Svc.Inspection.SealRound(ctx, "inspector", round.ID, round.Version)
	assertCode(t, err, apperr.CodeRuleViolation)
	// 回滚校验：轮次仍为未封存，且未生成任何异常。
	fresh, err := repo.Inspections.GetRound(ctx, env.Deps.DB, round.ID)
	env.Must(err)
	if fresh.Status != domain.RoundOpen {
		t.Fatalf("封存失败应回滚为未封存，实际 %s", fresh.Status)
	}
	anomalies, err := repo.Inspections.AnomaliesForLine(ctx, env.Deps.DB, line.ID)
	env.Must(err)
	if len(anomalies) != 0 {
		t.Fatalf("回滚后不应残留异常记录，实际 %d 条", len(anomalies))
	}
	// 补齐覆盖后封存成功。
	if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", round.ID, sections[2].ID, domain.EntryPass, ""); err != nil {
		t.Fatalf("补录失败: %v", err)
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", round.ID, fresh.Version); err != nil {
		t.Fatalf("补齐覆盖后应封存成功: %v", err)
	}
}

// TestInspectionAnomalyGeneratesWorkOrder 校验封存与异常生成事务：
// 高危异常（区段基础风险 >= 4）自动生成处置工单，中危仅生成异常档案。
func TestInspectionAnomalyGeneratesWorkOrder(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-I2")
	sections := env.AddSections(line.ID, 5) // 风险等级依次为 2,3,4,5,1

	round, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	for i, sec := range sections {
		result := domain.EntryPass
		if i == 2 || i == 3 || i == 4 { // 风险 4、5 为高危，风险 1 为中危
			result = domain.EntryAnomaly
		}
		if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", round.ID, sec.ID, result, ""); err != nil {
			t.Fatalf("录入巡检失败: %v", err)
		}
	}
	seal, err := env.Svc.Inspection.SealRound(ctx, "inspector", round.ID, round.Version)
	env.Must(err)
	if len(seal.Anomalies) != 3 {
		t.Fatalf("应生成 3 条异常，实际 %d", len(seal.Anomalies))
	}
	if len(seal.WorkOrders) != 2 {
		t.Fatalf("高危异常应生成 2 张处置工单，实际 %d", len(seal.WorkOrders))
	}
	severity := map[string]string{}
	for _, a := range seal.Anomalies {
		severity[a.SectionID] = a.Severity
	}
	if severity[sections[2].ID] != "high" || severity[sections[3].ID] != "high" || severity[sections[4].ID] != "medium" {
		t.Fatalf("异常严重度判定错误: %v", severity)
	}
}

// TestRecheckRoundMustLinkSealed 校验已存在封存轮次时复检必须显式关联。
func TestRecheckRoundMustLinkSealed(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-I3")
	sections := env.AddSections(line.ID, 2)

	// 例行轮次封存。
	routine, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	for _, sec := range sections {
		if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", routine.ID, sec.ID, domain.EntryPass, ""); err != nil {
			t.Fatalf("录入巡检失败: %v", err)
		}
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", routine.ID, routine.Version); err != nil {
		t.Fatalf("封存失败: %v", err)
	}
	// 模拟异常关闭标记。
	env.Must(repo.Lines.SetRecheckRequired(ctx, env.Deps.DB, line.ID, true, env.Clock.Now()))

	// 不关联已封存轮次的复检被拒绝。
	if _, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRecheck, ""); err == nil {
		t.Fatalf("存在已封存轮次时复检必须显式关联")
	}
	// 关联已封存轮次成功，封存后消解复检标记。
	recheck, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRecheck, routine.ID)
	env.Must(err)
	for _, sec := range sections {
		if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", recheck.ID, sec.ID, domain.EntryPass, ""); err != nil {
			t.Fatalf("录入复检失败: %v", err)
		}
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", recheck.ID, recheck.Version); err != nil {
		t.Fatalf("复检封存失败: %v", err)
	}
	lineAfter, err := env.Svc.Line.GetLine(ctx, line.ID)
	env.Must(err)
	if lineAfter.RecheckRequired != 0 {
		t.Fatalf("关联复检封存后应消解复检标记")
	}
}

// TestWorkOrderDeadlineValidation 校验工单截止时间必须晚于当前时间。
func TestWorkOrderDeadlineValidation(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-I4")
	sections := env.AddSections(line.ID, 1)
	_, err := env.Svc.WorkOrder.CreateWorkOrder(ctx, "maintainer", line.ID, service.CreateWorkOrderInput{
		Title: "过期工单", SectionIDs: []string{sections[0].ID},
		Crew: "检修二班", DeadlineAt: env.Clock.Now().Add(-time.Hour),
	})
	assertCode(t, err, apperr.CodeValidation)
}

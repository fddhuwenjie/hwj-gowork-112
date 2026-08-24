package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

// TestFullOperationChain 覆盖完整业务链：
// 线路建档 → 支架拓扑 → 气象规则启用 → 风速积雪采集 → 运营计划 →（天气预警由作业测试覆盖）
// 停运封锁 → 检修隔离 → 分区巡检（关联复检）→ 载荷试验 → 救援资源确认 → 复开复核 →
// 运营许可签发 → 复开运营，并校验每个窗口的环境与设备快照被冻结。
func TestFullOperationChain(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()

	// 1. 线路建档与支架拓扑。
	line := env.NewLine("RW-001")
	sections := env.AddSections(line.ID, 3)
	stations := env.AddStations(line.ID)

	// 2. 气象规则启用。
	rule := env.EnableRule(line.ID)
	if rule.Status != domain.RuleEnabled {
		t.Fatalf("规则应处于启用状态，实际 %s", rule.Status)
	}

	// 3. 风速积雪采集。
	env.RecordObs(line.ID)

	// 4. 运营计划：冻结快照。
	start := env.Clock.Now().Add(time.Hour)
	end := start.Add(4 * time.Hour)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID, start, end)
	env.Must(err)
	if len(win.Snapshot.Sections) != 3 {
		t.Fatalf("快照应冻结 3 个区段，实际 %d", len(win.Snapshot.Sections))
	}
	if win.Snapshot.Rule.ID != rule.ID || win.Snapshot.Rule.MaxLoadPct != 100 {
		t.Fatalf("快照应冻结启用规则与载荷上限")
	}
	if len(win.Snapshot.Stations) != len(stations) || !win.Snapshot.AllDevicesNormal() {
		t.Fatalf("快照应冻结全部站点设备状态且均为正常")
	}

	// 5. 开窗运营（开窗前补充新鲜观测锚点）。
	env.RecordObs(line.ID)
	win, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version)
	env.Must(err)
	if win.Status != domain.WindowOpen {
		t.Fatalf("窗口应为运营中，实际 %s", win.Status)
	}

	// 6. 窗口内保持气象连续并正常关闭一次。
	env.Clock.Add(5 * time.Minute)
	env.RecordObs(line.ID)
	env.Clock.Add(5 * time.Minute)
	env.RecordObs(line.ID)
	win, err = env.Svc.Window.CloseWindow(ctx, "dispatcher", win.ID, win.Version, "正常收车")
	env.Must(err)
	if win.Status != domain.WindowClosed {
		t.Fatalf("气象连续时应正常关闭，实际 %s（%s）", win.Status, win.CloseReason)
	}

	// 7. 再次开窗后遭遇极端天气，下达停运命令（幂等键）。
	win2, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now().Add(10*time.Minute), env.Clock.Now().Add(3*time.Hour))
	env.Must(err)
	env.RecordObs(line.ID)
	win2, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win2.ID, win2.Version)
	env.Must(err)
	issue, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", line.ID, "storm-001", "阵风超过停运阈值")
	env.Must(err)
	if issue.Lockout.ID == "" || issue.WorkOrder.ID == "" {
		t.Fatalf("停运命令应同事务生成封锁与隔离工单")
	}

	// 8. 校验：运营中窗口被异常关闭，线路进入必须复检状态。
	win2After, err := env.Svc.Window.GetWindow(ctx, win2.ID)
	env.Must(err)
	if win2After.Status != domain.WindowAbnormalClosed {
		t.Fatalf("停运后窗口应异常关闭，实际 %s", win2After.Status)
	}
	lineAfter, err := env.Svc.Line.GetLine(ctx, line.ID)
	env.Must(err)
	if lineAfter.RecheckRequired != 1 {
		t.Fatalf("异常关闭后线路应标记为必须关联复检")
	}

	// 9. 幂等重放：相同幂等键返回首次结果。
	replay, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", line.ID, "storm-001", "阵风超过停运阈值")
	env.Must(err)
	if !replay.Replayed || replay.Command.ID != issue.Command.ID {
		t.Fatalf("重复命令应命中幂等键并返回首次结果")
	}

	// 10. 异常关闭后只允许建立关联复检轮次。
	if _, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, ""); err == nil {
		t.Fatalf("必须复检状态下应禁止建立例行轮次")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != apperr.CodeRuleViolation {
		t.Fatalf("期望 RULE_VIOLATION，实际 %v", err)
	}

	// 11. 检修隔离：完成封锁隔离工单。
	finished, err := env.Svc.WorkOrder.FinishWorkOrder(ctx, "maintainer", issue.WorkOrder.ID, issue.WorkOrder.Version)
	env.Must(err)
	if finished.Status != domain.OrderDone {
		t.Fatalf("工单应完成，实际 %s", finished.Status)
	}

	// 12. 解除封锁。
	if _, err := env.Svc.Shutdown.ReleaseLockout(ctx, "dispatcher", issue.Lockout.ID); err != nil {
		t.Fatalf("解除封锁失败: %v", err)
	}

	// 13. 关联复检（首个复检轮次，无已封存轮次可关联）。
	// 时钟推进 45 分钟：检修与复检耗时，许可签发将晚于异常关闭时刻。
	env.Clock.Add(45 * time.Minute)
	round, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRecheck, "")
	env.Must(err)
	for _, sec := range sections {
		if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", round.ID, sec.ID, domain.EntryPass, "复检正常"); err != nil {
			t.Fatalf("录入复检记录失败: %v", err)
		}
	}
	seal, err := env.Svc.Inspection.SealRound(ctx, "inspector", round.ID, round.Version)
	env.Must(err)
	if seal.Round.Status != domain.RoundSealed {
		t.Fatalf("轮次应封存")
	}
	lineAfter, err = env.Svc.Line.GetLine(ctx, line.ID)
	env.Must(err)
	if lineAfter.RecheckRequired != 0 {
		t.Fatalf("复检封存后应消解必须复检标记")
	}

	// 14. 载荷试验（通过，同事务生成待复核许可）。
	lt, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		LoadPct: 100, Result: domain.TestPass,
	})
	env.Must(err)
	if lt.Permit == nil || lt.Permit.Status != domain.PermitPending {
		t.Fatalf("载荷试验通过应同事务生成待复核许可")
	}

	// 15. 救援预案与资源确认。
	plan, err := env.Svc.Rescue.CreatePlan(ctx, "dispatcher", line.ID, "雪崩救援预案", []string{"救援一队", "直升机", "担架队"})
	env.Must(err)
	if _, err := env.Svc.Rescue.ActivatePlan(ctx, "dispatcher", plan.ID, plan.Version); err != nil {
		t.Fatalf("生效预案失败: %v", err)
	}
	if _, err := env.Svc.Rescue.ConfirmPlan(ctx, "dispatcher", plan.ID, "救援队长", "资源就位"); err != nil {
		t.Fatalf("救援确认失败: %v", err)
	}

	// 16. 复开复核与许可签发。
	reviewed, err := env.Svc.Permit.ReviewPermit(ctx, "safety", lt.Permit.ID, lt.Permit.Version)
	env.Must(err)
	if !reviewed.Conditions.AllMet() {
		t.Fatalf("复开条件应全部满足，缺口: %v", reviewed.Conditions.Gaps)
	}
	issued, err := env.Svc.Permit.IssuePermit(ctx, "safety", lt.Permit.ID, reviewed.Version)
	env.Must(err)
	if issued.Status != domain.PermitIssued || issued.ExpiresAt == nil {
		t.Fatalf("许可应签发并带有效期")
	}

	// 17. 复开运营：新窗口可正常打开。
	win3, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now().Add(time.Hour), env.Clock.Now().Add(5*time.Hour))
	env.Must(err)
	env.RecordObs(line.ID)
	win3, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win3.ID, win3.Version)
	env.Must(err)
	if win3.Status != domain.WindowOpen {
		t.Fatalf("取得许可后应可复开运营，实际 %s", win3.Status)
	}
}

// TestWindowSnapshotFrozenAcrossRuleChange 校验窗口冻结的规则不随后续版本切换而改变。
func TestWindowSnapshotFrozenAcrossRuleChange(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-002")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	ruleV1 := env.EnableRule(line.ID)
	env.RecordObs(line.ID)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now().Add(time.Hour), env.Clock.Now().Add(2*time.Hour))
	env.Must(err)
	// 创建并启用更严格的第二版规则。
	ruleV2, err := env.Svc.Rule.CreateRule(ctx, "dispatcher", line.ID, service.CreateRuleInput{
		WindWarnMs: 10, WindStopMs: 14,
		VisibilityWarnM: 1000, VisibilityStopM: 500,
		SnowfallWarnCm: 8, SnowfallStopCm: 20,
		MaxLoadPct: 80,
	})
	env.Must(err)
	if _, err := env.Svc.Rule.EnableRule(ctx, "dispatcher", ruleV2.ID, ruleV2.Version); err != nil {
		t.Fatalf("启用第二版规则失败: %v", err)
	}
	// 窗口快照仍冻结第一版规则。
	fresh, err := env.Svc.Window.GetWindow(ctx, win.ID)
	env.Must(err)
	if fresh.Snapshot.Rule.ID != ruleV1.ID || fresh.Snapshot.Rule.WindStopMs != 17 {
		t.Fatalf("窗口应冻结创建时刻的规则版本 v%d，实际快照规则 %s",
			ruleV1.VersionNo, fresh.Snapshot.Rule.ID)
	}
}

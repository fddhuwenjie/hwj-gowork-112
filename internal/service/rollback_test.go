package service_test

import (
	"testing"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

// TestShutdownRollbackOnFailure 校验停运封锁与工单启用事务的完整回滚：
// 线路不存在时事务在命令插入后失败，命令与封锁均不得残留，
// 且同一幂等键可在修正后再次使用。
func TestShutdownRollbackOnFailure(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-R1")

	// 对不存在线路下达命令：事务内部失败，应整体回滚。
	_, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", "ln_不存在", "key-rollback", "测试回滚")
	assertCode(t, err, apperr.CodeNotFound)
	if _, err := repo.Shutdowns.CommandByKey(ctx, env.Deps.DB, "key-rollback"); !repo.IsNoRows(err) {
		t.Fatalf("回滚后命令不应残留")
	}
	// 同一幂等键对有效线路重新下达应成功。
	issue, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", line.ID, "key-rollback", "大风")
	env.Must(err)
	if issue.Command.LineID != line.ID {
		t.Fatalf("幂等键未被失败事务占用")
	}
}

// TestLoadTestRollbackOnInvalidOrder 校验载荷试验与复开许可事务的完整回滚：
// 关联工单属于其它线路时，试验记录与许可均不得残留。
func TestLoadTestRollbackOnInvalidOrder(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	lineA := env.NewLine("RW-R2")
	lineB := env.NewLine("RW-R3")
	sectionsB := env.AddSections(lineB.ID, 1)
	orderB, err := env.Svc.WorkOrder.CreateWorkOrder(ctx, "maintainer", lineB.ID, service.CreateWorkOrderInput{
		Title: "B 线检修", SectionIDs: []string{sectionsB[0].ID},
		Crew: "检修一班", DeadlineAt: env.Clock.Now().Add(8 * 3600 * 1e9),
	})
	env.Must(err)

	_, err = env.Svc.LoadTest.RecordLoadTest(ctx, "tester", lineA.ID, service.RecordLoadTestInput{
		WorkOrderID: orderB.ID, LoadPct: 100, Result: domain.TestPass,
	})
	assertCode(t, err, apperr.CodeValidation)
	// 回滚校验：A 线不应残留任何试验记录与许可。
	tests, err := env.Svc.LoadTest.ListLoadTests(ctx, lineA.ID, "", 10)
	env.Must(err)
	if len(tests.Items) != 0 {
		t.Fatalf("回滚后试验记录不应残留，实际 %d 条", len(tests.Items))
	}
	permits, err := env.Svc.Permit.ListPermits(ctx, lineA.ID, "", 10, "")
	env.Must(err)
	if len(permits.Items) != 0 {
		t.Fatalf("回滚后许可不应残留，实际 %d 条", len(permits.Items))
	}
}

// TestLoadTestRollbackOnNonexistentOrder 校验关联工单不存在时的完整回滚。
// 现场表现：值班员误填不存在的检修工单编号，接口提示关联无效后，
// 失败操作仍残留试验记录。失败业务不应产生任何试验或许可。
func TestLoadTestRollbackOnNonexistentOrder(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-R2B")

	// 关联一个根本不存在的工单编号。
	_, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		WorkOrderID: "wo_不存在", LoadPct: 100, Result: domain.TestPass,
	})
	assertCode(t, err, apperr.CodeValidation)

	// 失败事务不得残留任何试验记录与许可。
	tests, err := env.Svc.LoadTest.ListLoadTests(ctx, line.ID, "", 10)
	env.Must(err)
	if len(tests.Items) != 0 {
		t.Fatalf("关联工单不存在失败后试验记录不应残留，实际 %d 条", len(tests.Items))
	}
	permits, err := env.Svc.Permit.ListPermits(ctx, line.ID, "", 10, "")
	env.Must(err)
	if len(permits.Items) != 0 {
		t.Fatalf("关联工单不存在失败后许可不应残留，实际 %d 条", len(permits.Items))
	}
}

// TestLoadTestAtomicOnPass 校验试验通过时试验记录与许可同事务生成：
// 二者要么同时成功落库，要么同时不存在。
func TestLoadTestAtomicOnPass(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-R2C")

	lt, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		LoadPct: 100, Result: domain.TestPass,
	})
	env.Must(err)
	if lt.Permit == nil || lt.Permit.Status != domain.PermitPending {
		t.Fatalf("载荷试验通过应同事务生成待复核许可")
	}
	// 试验记录与许可同时落库。
	tests, err := env.Svc.LoadTest.ListLoadTests(ctx, line.ID, "", 10)
	env.Must(err)
	if len(tests.Items) != 1 || tests.Items[0].ID != lt.LoadTest.ID {
		t.Fatalf("试验通过应落库 1 条记录，实际 %v", tests.Items)
	}
	permits, err := env.Svc.Permit.ListPermits(ctx, line.ID, "", 10, "")
	env.Must(err)
	if len(permits.Items) != 1 || permits.Items[0].ID != lt.Permit.ID {
		t.Fatalf("试验通过应同事务落库 1 条许可，实际 %v", permits.Items)
	}
}

// TestOptimisticLock 校验状态变更乐观锁：
// 携带过期版本号的更新被拒绝，最新版本号的更新成功。
func TestOptimisticLock(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-R4")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	rule := env.EnableRule(line.ID)

	// 线路状态：版本 1 已过期（当前版本 2）。
	_, err := env.Svc.Line.UpdateLineStatus(ctx, "dispatcher", line.ID, domain.LineSuspended, 1)
	assertCode(t, err, apperr.CodeVersionConflict)
	suspended, err := env.Svc.Line.UpdateLineStatus(ctx, "dispatcher", line.ID, domain.LineSuspended, line.Version)
	env.Must(err)
	if suspended.Version != line.Version+1 {
		t.Fatalf("乐观锁更新应递增版本号")
	}

	// 规则启用：草稿版本需正确版本号（先创建第二版草稿）。
	draft, err := env.Svc.Rule.CreateRule(ctx, "dispatcher", line.ID, service.CreateRuleInput{
		WindWarnMs: 11, WindStopMs: 16,
		VisibilityWarnM: 900, VisibilityStopM: 400,
		SnowfallWarnCm: 9, SnowfallStopCm: 22,
		MaxLoadPct: 90,
	})
	env.Must(err)
	_, err = env.Svc.Rule.EnableRule(ctx, "dispatcher", draft.ID, draft.Version+99)
	assertCode(t, err, apperr.CodeVersionConflict)
	if _, err := env.Svc.Rule.EnableRule(ctx, "dispatcher", draft.ID, draft.Version); err != nil {
		t.Fatalf("正确版本号应启用成功: %v", err)
	}
	_ = rule
}

// TestWindowOpenOptimisticLock 校验窗口开窗乐观锁。
func TestWindowOpenOptimisticLock(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-R5")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now(), env.Clock.Now().Add(2*3600*1e9))
	env.Must(err)
	_, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version+7)
	assertCode(t, err, apperr.CodeVersionConflict)
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version); err != nil {
		t.Fatalf("正确版本号应开窗成功: %v", err)
	}
}

// TestStateMachineRejectsIllegalTransition 校验状态机拒绝非法转换。
func TestStateMachineRejectsIllegalTransition(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line, err := env.Svc.Line.CreateLine(ctx, "dispatcher", service.CreateLineInput{
		Code: "RW-R6", Name: "状态机测试", Region: "测试山区",
	})
	env.Must(err)
	// 草稿不能直接暂停。
	_, err = env.Svc.Line.UpdateLineStatus(ctx, "dispatcher", line.ID, domain.LineSuspended, line.Version)
	assertCode(t, err, apperr.CodeStateConflict)
	// 关闭后的窗口不能再打开。
	full := env.NewLine("RW-R7")
	env.AddSections(full.ID, 1)
	env.AddStations(full.ID)
	env.EnableRule(full.ID)
	env.RecordObs(full.ID)
	win := openWindowNow(t, env, full.ID)
	closed, err := env.Svc.Window.CloseWindow(ctx, "dispatcher", win.ID, win.Version, "收车")
	env.Must(err)
	_, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", closed.ID, closed.Version)
	assertCode(t, err, apperr.CodeStateConflict)
}

// TestPermitIssueBlockedWhenConditionsMissing 校验条件未满足时禁止签发许可。
func TestPermitIssueBlockedWhenConditionsMissing(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-R8")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	// 仅做载荷试验，不做巡检与救援确认。
	lt, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		LoadPct: 100, Result: domain.TestPass,
	})
	env.Must(err)
	_, err = env.Svc.Permit.IssuePermit(ctx, "safety", lt.Permit.ID, lt.Permit.Version)
	assertCode(t, err, apperr.CodeRuleViolation)
	// 复核快照中应包含中文缺口。
	reviewed, err := env.Svc.Permit.ReviewPermit(ctx, "safety", lt.Permit.ID, lt.Permit.Version)
	env.Must(err)
	if len(reviewed.Conditions.Gaps) == 0 {
		t.Fatalf("复核应输出复开条件缺口")
	}
}

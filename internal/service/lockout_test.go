package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/repo"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

// TestLockoutConflictsWithWindow 校验检修封锁不得与运营窗口冲突（两个方向）。
func TestLockoutConflictsWithWindow(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-L1")
	sections := env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)

	// 方向一：窗口运营中时禁止创建检修工单。
	win := openWindowNow(t, env, line.ID)
	_, err := env.Svc.WorkOrder.CreateWorkOrder(ctx, "maintainer", line.ID, service.CreateWorkOrderInput{
		Title: "抱索器检修", SectionIDs: []string{sections[0].ID},
		Crew: "检修一班", DeadlineAt: env.Clock.Now().Add(8 * time.Hour),
	})
	assertCode(t, err, apperr.CodeStateConflict)

	// 关闭窗口后创建工单成功，但开工前新开窗口应被工单阻断。
	if _, err := env.Svc.Window.CloseWindow(ctx, "dispatcher", win.ID, win.Version, "收车"); err != nil {
		t.Fatalf("关窗失败: %v", err)
	}
	order, err := env.Svc.WorkOrder.CreateWorkOrder(ctx, "maintainer", line.ID, service.CreateWorkOrderInput{
		Title: "抱索器检修", SectionIDs: []string{sections[0].ID},
		Crew: "检修一班", DeadlineAt: env.Clock.Now().Add(8 * time.Hour),
	})
	env.Must(err)
	win2, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now(), env.Clock.Now().Add(2*time.Hour))
	env.Must(err)
	env.RecordObs(line.ID)
	_, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win2.ID, win2.Version)
	assertCode(t, err, apperr.CodeStateConflict)

	// 方向二：工单完工后开窗放行。
	if _, err := env.Svc.WorkOrder.FinishWorkOrder(ctx, "maintainer", order.ID, order.Version); err != nil {
		t.Fatalf("完工失败: %v", err)
	}
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win2.ID, win2.Version); err != nil {
		t.Fatalf("工单完工后应可开窗: %v", err)
	}
}

// TestShutdownIdempotency 校验停运命令幂等键语义。
func TestShutdownIdempotency(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	lineA := env.NewLine("RW-L2")
	lineB := env.NewLine("RW-L3")

	first, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", lineA.ID, "key-1", "大风预警")
	env.Must(err)
	// 相同线路 + 相同键：重放，不重复执行。
	second, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", lineA.ID, "key-1", "大风预警")
	env.Must(err)
	if !second.Replayed || second.Command.ID != first.Command.ID {
		t.Fatalf("相同幂等键应返回首次命令")
	}
	// 不同线路复用同一键：冲突。
	_, err = env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", lineB.ID, "key-1", "大风预警")
	assertCode(t, err, apperr.CodeIdemConflict)
	// 命令列表仅包含首次命令。
	page, err := env.Svc.Shutdown.ListCommands(ctx, lineA.ID, "", 10)
	env.Must(err)
	if len(page.Items) != 1 {
		t.Fatalf("幂等重放不应产生新命令，实际 %d 条", len(page.Items))
	}
}

// TestActiveLockoutBlocksOpen 校验活动封锁禁止开窗。
func TestActiveLockoutBlocksOpen(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-L4")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)

	issue, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", line.ID, "key-lock", "线路异物")
	env.Must(err)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now(), env.Clock.Now().Add(time.Hour))
	env.Must(err)
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version); err == nil {
		t.Fatalf("活动封锁期间应禁止开窗")
	}
	// 解除封锁并完成隔离工单后方可开窗。
	if _, err := env.Svc.Shutdown.ReleaseLockout(ctx, "dispatcher", issue.Lockout.ID); err != nil {
		t.Fatalf("解除封锁失败: %v", err)
	}
	if _, err := env.Svc.WorkOrder.FinishWorkOrder(ctx, "maintainer", issue.WorkOrder.ID, issue.WorkOrder.Version); err != nil {
		t.Fatalf("完成隔离工单失败: %v", err)
	}
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version); err != nil {
		t.Fatalf("封锁解除后应可开窗: %v", err)
	}
}

// TestReleaseLockoutRepeatedReleaseRejected 校验重复解除封锁返回状态冲突，
// 保留原有解除时刻，且不产生重复审计记录。
// 复现现场问题：网络重试让同一解除请求再次到达时，旧实现把已解除封锁当成成功，
// 使值班人员误以为重复操作仍然有效。
func TestReleaseLockoutRepeatedReleaseRejected(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-RL1")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)

	issue, err := env.Svc.Shutdown.IssueCommand(ctx, "dispatcher", line.ID, "key-rr", "大风")
	env.Must(err)

	// 首次解除成功，记录解除时刻。
	first, err := env.Svc.Shutdown.ReleaseLockout(ctx, "dispatcher", issue.Lockout.ID)
	env.Must(err)
	if first.Active || first.ReleasedAt == nil {
		t.Fatalf("首次解除后封锁应处于已解除状态，实际 active=%v released_at=%v", first.Active, first.ReleasedAt)
	}
	firstReleasedAt := *first.ReleasedAt

	// 网络重试：同一解除请求再次到达，应明确提示状态冲突，而非再次成功。
	_, err = env.Svc.Shutdown.ReleaseLockout(ctx, "dispatcher", issue.Lockout.ID)
	assertCode(t, err, apperr.CodeStateConflict)

	// 原有解除时刻必须保留，不被重复请求覆盖。
	if _, err := env.Svc.Shutdown.ReleaseLockout(ctx, "dispatcher", issue.Lockout.ID); err == nil {
		t.Fatalf("第三次解除仍应冲突")
	}
	current, err := env.Svc.Shutdown.ListLockouts(ctx, line.ID, "", 10)
	env.Must(err)
	if len(current.Items) != 1 {
		t.Fatalf("封锁记录应唯一，实际 %d 条", len(current.Items))
	}
	if current.Items[0].Active {
		t.Fatalf("封锁应保持已解除状态")
	}
	if current.Items[0].ReleasedAt == nil || !current.Items[0].ReleasedAt.Equal(firstReleasedAt) {
		t.Fatalf("原有解除时刻应保留，首次 %v，当前 %v", firstReleasedAt, current.Items[0].ReleasedAt)
	}

	// 审计仅记录首次解除，重复解除不追加 release 事件。
	audits, err := repo.Audits.List(ctx, env.Deps.DB, "lockout", issue.Lockout.ID, "", 100)
	env.Must(err)
	releases := 0
	for _, e := range audits.Items {
		if e.Action == "release" {
			releases++
		}
	}
	if releases != 1 {
		t.Fatalf("重复解除不应追加审计记录，期望 1 条 release，实际 %d 条", releases)
	}
}

// assertCode 断言错误为指定业务错误码。
func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误码 %s，实际无错误", code)
	}
	ae, ok := apperr.As(err)
	if !ok || ae.Code != code {
		t.Fatalf("期望错误码 %s，实际 %v", code, err)
	}
}

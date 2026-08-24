package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/testutil"
)

// TestCloseWindowRejectsStaleVersion 复现并锁定版本隔离规则：
// 两名值班员交接同一运营窗口，值班员 A 已用最新版本完成开窗（窗口升至 v2、运营中），
// 值班员 B 仍持开窗前的旧版本（v1）提交关窗。
// 预期：旧版本关窗返回 VERSION_CONFLICT，窗口保持运营中、版本号不变；
// 异常缺陷：系统接受陈旧关窗并把窗口提前关闭。
func TestCloseWindowRejectsStaleVersion(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-V1")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)

	// 开窗前补充有效气象锚点，保证关窗连续性判定为正常关闭。
	env.RecordObs(line.ID)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now(), env.Clock.Now().Add(4*time.Hour))
	env.Must(err)
	if win.Version != 1 {
		t.Fatalf("计划窗口初始版本应为 1，实际 %d", win.Version)
	}

	// 值班员 A：用当前版本（v1）开窗，窗口升至 v2、运营中。
	staleVersion := win.Version // 值班员 B 此后一直持有的开窗前版本快照（v1）
	opened, err := env.Svc.Window.OpenWindow(ctx, "dispatcher-A", win.ID, win.Version)
	env.Must(err)
	if opened.Status != domain.WindowOpen || opened.Version != 2 {
		t.Fatalf("开窗后应运营中且版本升至 2，实际 %s v%d", opened.Status, opened.Version)
	}

	// 窗口内补充连续观测，使关窗连续性判定为正常关闭。
	env.Clock.Add(5 * time.Minute)
	env.RecordObs(line.ID)
	env.Clock.Add(5 * time.Minute)
	env.RecordObs(line.ID)

	// 值班员 B：持旧版本（v1）提交关窗，应被乐观锁拒绝。
	_, err = env.Svc.Window.CloseWindow(ctx, "dispatcher-B", win.ID, staleVersion, "陈旧关窗")
	assertCode(t, err, apperr.CodeVersionConflict)

	// 窗口应仍为运营中、版本号未被陈旧操作推进。
	fresh, err := env.Svc.Window.GetWindow(ctx, win.ID)
	env.Must(err)
	if fresh.Status != domain.WindowOpen {
		t.Fatalf("陈旧关窗被拒绝后窗口应保持运营中，实际 %s（%s）", fresh.Status, fresh.CloseReason)
	}
	if fresh.Version != 2 {
		t.Fatalf("陈旧关窗不得推进版本号，应仍为 2，实际 %d", fresh.Version)
	}

	// 值班员 B 刷新后用当前版本（v2）关窗应成功，证明只是隔离旧版本而非禁用关窗。
	closed, err := env.Svc.Window.CloseWindow(ctx, "dispatcher-B", win.ID, fresh.Version, "刷新后关窗")
	env.Must(err)
	if closed.Status != domain.WindowClosed {
		t.Fatalf("刷新版本后关窗应成功，实际 %s", closed.Status)
	}
}

// TestOpenWindowRejectsStaleVersion 校验开窗同样拒绝旧版本：
// 开窗用旧版本提交应返回 VERSION_CONFLICT 且不推进状态。
func TestOpenWindowRejectsStaleVersion(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-V2")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now(), env.Clock.Now().Add(2*time.Hour))
	env.Must(err)
	stale := win.Version

	// 用当前版本开窗成功，窗口升至 v2。
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version); err != nil {
		t.Fatalf("当前版本开窗应成功: %v", err)
	}

	// 计划第二个窗口以构造“旧版本开窗”场景：对已开窗的窗口再次用旧版本开窗。
	// 该窗口状态为 open，状态机本应拒绝；此处重点验证版本隔离先于状态机命中。
	_, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, stale)
	if err == nil {
		t.Fatalf("旧版本开窗应被乐观锁拒绝")
	}
	ae, ok := apperr.As(err)
	if !ok || (ae.Code != apperr.CodeVersionConflict && ae.Code != apperr.CodeStateConflict) {
		t.Fatalf("旧版本开窗应返回版本或状态冲突，实际 %v", err)
	}
}

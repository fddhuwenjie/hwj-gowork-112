package service_test

import (
	"context"
	"io"
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/jobs"
	"sudao/internal/logx"
	"sudao/internal/testutil"
)

// newJobScheduler 装配后台作业调度器，用于在服务层测试中驱动窗口临期作业。
func newJobScheduler(env *testutil.Env) *jobs.Scheduler {
	return jobs.NewSchedulerWithWorkers(env.Deps.DB, env.Clock, env.Deps.Cfg,
		logx.NewTo(io.Discard, 0), env.Svc, env.Deps)
}

// TestCancelledWindowRejectsLateOpenRequest 回归：运营计划因超过结束时间仍未开窗被
// 后台自动取消后，离线终端补交的迟到开窗请求必须被明确拒绝，且不得改动原状态。
// 已取消是终态，迟到请求既不能把它变回运营中，也不能因此阻塞同线路后续计划。
func TestCancelledWindowRejectsLateOpenRequest(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	line := env.NewLine("RW-C1")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)

	// 计划一个已过结束时间的窗口：会被窗口临期作业自动取消。
	pastStart := env.Clock.Now().Add(-2 * time.Hour)
	pastEnd := env.Clock.Now().Add(-time.Hour)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID, pastStart, pastEnd)
	env.Must(err)
	if win.Status != domain.WindowPlanned {
		t.Fatalf("窗口初始应为已计划，实际 %s", win.Status)
	}

	// 运行窗口临期作业：逾期未开窗的计划窗口被自动取消。
	sched := newJobScheduler(env)
	env.Must(sched.Enqueue(ctx, jobs.KindWindowExpiry))
	env.Must(sched.ProcessDue(ctx, 10))

	cancelled, err := env.Svc.Window.GetWindow(ctx, win.ID)
	env.Must(err)
	if cancelled.Status != domain.WindowCancelled {
		t.Fatalf("逾期未开窗的计划窗口应自动取消，实际 %s", cancelled.Status)
	}
	if cancelled.Version != win.Version+1 {
		t.Fatalf("自动取消应递增版本号")
	}

	// 离线终端补交的迟到开窗请求：必须被明确拒绝，且不得改动原状态。
	// 使用自动取消后的最新版本号，排除乐观锁干扰，聚焦状态机终态保护。
	_, err = env.Svc.Window.OpenWindow(ctx, "offline-terminal", cancelled.ID, cancelled.Version)
	if ae, ok := apperr.As(err); !ok || ae.Code != apperr.CodeStateConflict {
		t.Fatalf("迟到开窗请求应返回 STATE_CONFLICT，实际 %v", err)
	}

	// 原状态保持终态，版本不变（未发生任何写入）。
	fresh, err := env.Svc.Window.GetWindow(ctx, win.ID)
	env.Must(err)
	if fresh.Status != domain.WindowCancelled {
		t.Fatalf("迟到请求不得改动已取消窗口状态，实际 %s", fresh.Status)
	}
	if fresh.Version != cancelled.Version {
		t.Fatalf("迟到请求不得改动已取消窗口版本号，实际 %d", fresh.Version)
	}
	if fresh.CloseReason != cancelled.CloseReason {
		t.Fatalf("迟到请求不得改动取消原因")
	}

	// 同线路后续计划窗口不受被拒请求影响，仍可正常制定与开窗。
	win2, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now().Add(time.Hour), env.Clock.Now().Add(3*time.Hour))
	env.Must(err)
	if win2.Status != domain.WindowPlanned {
		t.Fatalf("后续计划窗口应正常制定，实际 %s", win2.Status)
	}
	env.RecordObs(line.ID)
	opened, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win2.ID, win2.Version)
	env.Must(err)
	if opened.Status != domain.WindowOpen {
		t.Fatalf("后续窗口应正常开窗，实际 %s", opened.Status)
	}
}

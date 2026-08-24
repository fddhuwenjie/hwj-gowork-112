package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"sudao/internal/domain"
	"sudao/internal/jobs"
	"sudao/internal/logx"
	"sudao/internal/repo"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

// newScheduler 为测试装配调度器（注册全部周期作业）。
func newScheduler(env *testutil.Env) *jobs.Scheduler {
	return jobs.NewSchedulerWithWorkers(env.Deps.DB, env.Clock, env.Deps.Cfg,
		logx.NewTo(testWriter(env.T), 0), env.Svc, env.Deps)
}

// testWriter 将日志丢弃（保持测试输出干净）。
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func testWriter(t *testing.T) discard {
	t.Helper()
	return discard{}
}

// TestWeatherScanTriggersShutdown 校验极端天气扫描：
// 最新观测达到停运阈值时自动下达停运命令；重复扫描命中幂等键不产生第二次封锁。
func TestWeatherScanTriggersShutdown(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	line := env.NewLine("RW-J1")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	// 停运级观测：风速 20 >= 停运阈值 17。
	env.RecordObsAt(line.ID, env.Clock.Now(), 20, 2000, 2)

	sched := newScheduler(env)
	env.Must(sched.Enqueue(ctx, jobs.KindWeatherScan))
	env.Must(sched.ProcessDue(ctx, 10))

	// 应生成封锁与隔离工单。
	lockout, err := repo.Shutdowns.ActiveLockoutForLine(ctx, env.Deps.DB, line.ID)
	env.Must(err)
	if !lockout.Active {
		t.Fatalf("极端天气扫描应建立活动封锁")
	}
	// 再次扫描：幂等键去重，命令总数仍为 1。
	env.Must(sched.Enqueue(ctx, jobs.KindWeatherScan))
	env.Must(sched.ProcessDue(ctx, 10))
	cmds, err := repo.Shutdowns.ListCommands(ctx, env.Deps.DB, line.ID, "", 10)
	env.Must(err)
	if len(cmds.Items) != 1 {
		t.Fatalf("重复扫描不应产生第二次停运命令，实际 %d 条", len(cmds.Items))
	}
}

// TestWeatherScanWarnAlert 校验预警级观测生成预警且按去重窗口抑制。
func TestWeatherScanWarnAlert(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	line := env.NewLine("RW-J2")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	// 预警级观测：风速 13 ∈ [12, 17)。
	env.RecordObsAt(line.ID, env.Clock.Now(), 13, 2000, 2)

	sched := newScheduler(env)
	env.Must(sched.Enqueue(ctx, jobs.KindWeatherScan))
	env.Must(sched.ProcessDue(ctx, 10))
	env.Must(sched.Enqueue(ctx, jobs.KindWeatherScan))
	env.Must(sched.ProcessDue(ctx, 10))

	alerts, err := repo.Alerts.ListPage(ctx, env.Deps.DB, line.ID, "", 10)
	env.Must(err)
	if len(alerts.Items) != 1 {
		t.Fatalf("预警去重窗口内应仅生成 1 条预警，实际 %d 条", len(alerts.Items))
	}
	if alerts.Items[0].Level != domain.AlertWarn {
		t.Fatalf("预警等级应为 warn")
	}
}

// TestMaintenanceTimeoutJob 校验检修超时作业。
func TestMaintenanceTimeoutJob(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	line := env.NewLine("RW-J3")
	sections := env.AddSections(line.ID, 1)
	order, err := env.Svc.WorkOrder.CreateWorkOrder(ctx, "maintainer", line.ID, service.CreateWorkOrderInput{
		Title: "超时工单", SectionIDs: []string{sections[0].ID},
		Crew: "检修三班", DeadlineAt: env.Clock.Now().Add(time.Hour),
	})
	env.Must(err)
	env.Clock.Add(2 * time.Hour)

	sched := newScheduler(env)
	env.Must(sched.Enqueue(ctx, jobs.KindMaintenanceTimeout))
	env.Must(sched.ProcessDue(ctx, 10))

	fresh, err := repo.WorkOrders.Get(ctx, env.Deps.DB, order.ID)
	env.Must(err)
	if fresh.Status != domain.OrderTimeout {
		t.Fatalf("超过截止时间的工单应标记为超时，实际 %s", fresh.Status)
	}
}

// TestWindowExpiryJob 校验运营窗口临期作业：
// 超过计划结束的运营中窗口自动关闭，未开窗的计划窗口自动取消。
func TestWindowExpiryJob(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	line := env.NewLine("RW-J4")
	env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)

	// 运营中窗口，计划 1 小时后结束。
	open, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		env.Clock.Now(), env.Clock.Now().Add(time.Hour))
	env.Must(err)
	open, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", open.ID, open.Version)
	env.Must(err)
	// 计划窗口（另一条线路），计划结束已过。
	line2 := env.NewLine("RW-J5")
	env.AddSections(line2.ID, 1)
	env.AddStations(line2.ID)
	env.EnableRule(line2.ID)
	planned, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line2.ID,
		env.Clock.Now().Add(-2*time.Hour), env.Clock.Now().Add(-time.Hour))
	env.Must(err)

	// 时钟越过计划结束，期间按 maxGap（10 分钟）边界保持观测连续。
	for i := 0; i < 6; i++ {
		env.Clock.Add(10 * time.Minute)
		env.RecordObs(line.ID)
	}
	env.Clock.Add(time.Minute)

	sched := newScheduler(env)
	env.Must(sched.Enqueue(ctx, jobs.KindWindowExpiry))
	env.Must(sched.ProcessDue(ctx, 10))

	openAfter, err := repo.Windows.Get(ctx, env.Deps.DB, open.ID)
	env.Must(err)
	if openAfter.Status != domain.WindowClosed {
		t.Fatalf("超过计划结束的运营中窗口应自动正常关闭，实际 %s（%s）",
			openAfter.Status, openAfter.CloseReason)
	}
	plannedAfter, err := repo.Windows.Get(ctx, env.Deps.DB, planned.ID)
	env.Must(err)
	if plannedAfter.Status != domain.WindowCancelled {
		t.Fatalf("逾期未开窗的计划窗口应自动取消，实际 %s", plannedAfter.Status)
	}
}

// TestPermitExpiryJob 校验许可到期作业。
func TestPermitExpiryJob(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	line := env.NewLine("RW-J6")
	sections := env.AddSections(line.ID, 1)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	round, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", round.ID, sections[0].ID, domain.EntryPass, ""); err != nil {
		t.Fatalf("录入巡检失败: %v", err)
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", round.ID, round.Version); err != nil {
		t.Fatalf("封存失败: %v", err)
	}
	lt, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		LoadPct: 100, Result: domain.TestPass,
	})
	env.Must(err)
	plan, err := env.Svc.Rescue.CreatePlan(ctx, "dispatcher", line.ID, "预案", []string{"救援队"})
	env.Must(err)
	if _, err := env.Svc.Rescue.ActivatePlan(ctx, "dispatcher", plan.ID, plan.Version); err != nil {
		t.Fatalf("生效预案失败: %v", err)
	}
	if _, err := env.Svc.Rescue.ConfirmPlan(ctx, "dispatcher", plan.ID, "队长", ""); err != nil {
		t.Fatalf("救援确认失败: %v", err)
	}
	issued, err := env.Svc.Permit.IssuePermit(ctx, "safety", lt.Permit.ID, lt.Permit.Version)
	env.Must(err)

	// 时钟越过许可有效期。
	env.Clock.Add(25 * time.Hour)
	sched := newScheduler(env)
	env.Must(sched.Enqueue(ctx, jobs.KindPermitExpiry))
	env.Must(sched.ProcessDue(ctx, 10))

	fresh, err := repo.Permits.Get(ctx, env.Deps.DB, issued.ID)
	env.Must(err)
	if fresh.Status != domain.PermitExpired {
		t.Fatalf("超过有效期的许可应标记为到期，实际 %s", fresh.Status)
	}
}

// TestFailedJobRetry 校验失败作业按退避重试直至成功。
func TestFailedJobRetry(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	sched := jobs.NewScheduler(env.Deps.DB, env.Clock, env.Deps.Cfg, logx.NewTo(discard{}, 0))

	attempts := 0
	sched.Register("flaky", func(ctx context.Context) error {
		attempts++
		if attempts < 3 {
			return errors.New("模拟失败")
		}
		return nil
	}, 0)

	env.Must(sched.Enqueue(ctx, "flaky"))
	// 第一次：失败，attempts=1，进入退避。
	env.Must(sched.ProcessDue(ctx, 10))
	run := lastRun(t, env, "flaky")
	if run.Status != domain.JobFailed || run.Attempts != 1 {
		t.Fatalf("首次执行应失败且 attempts=1，实际 %s/%d", run.Status, run.Attempts)
	}
	// 退避未到期：重试不发生。
	env.Must(sched.ProcessDue(ctx, 10))
	if attempts != 1 {
		t.Fatalf("退避未到期不应重试")
	}
	// 越过退避时间：第二次失败。
	env.Clock.Add(2 * time.Minute)
	env.Must(sched.ProcessDue(ctx, 10))
	if attempts != 2 {
		t.Fatalf("越过退避时间应执行第二次")
	}
	// 第三次成功。
	env.Clock.Add(3 * time.Minute)
	env.Must(sched.ProcessDue(ctx, 10))
	run = lastRun(t, env, "flaky")
	if run.Status != domain.JobDone || run.Attempts != 3 {
		t.Fatalf("第三次应成功且 attempts=3，实际 %s/%d", run.Status, run.Attempts)
	}
}

// TestRestartRecovery 校验重启恢复：
// 服务崩溃遗留“执行中”记录，新调度器启动时恢复为待执行并继续完成。
func TestRestartRecovery(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	// 模拟崩溃现场：直接写入一条 running 记录。
	now := env.Clock.Now()
	stale := domain.JobRun{
		ID: domain.NewID("job", now), Kind: "recovered", Status: domain.JobRunning,
		Attempts: 1, MaxAttempts: 5, RunAfter: now, CreatedAt: now, UpdatedAt: now,
	}
	env.Must(repo.Jobs.Insert(ctx, env.Deps.DB, stale))

	// “重启”：新调度器恢复中断记录。
	sched := jobs.NewScheduler(env.Deps.DB, env.Clock, env.Deps.Cfg, logx.NewTo(discard{}, 0))
	recovered, err := sched.Recover(ctx)
	env.Must(err)
	if recovered != 1 {
		t.Fatalf("应恢复 1 条中断记录，实际 %d", recovered)
	}
	done := false
	sched.Register("recovered", func(ctx context.Context) error {
		done = true
		return nil
	}, 0)
	env.Must(sched.ProcessDue(ctx, 10))
	if !done {
		t.Fatalf("恢复的作业应被重新执行")
	}
	run, err := repo.Jobs.Get(ctx, env.Deps.DB, stale.ID)
	env.Must(err)
	if run.Status != domain.JobDone {
		t.Fatalf("恢复执行后应为成功状态，实际 %s", run.Status)
	}
}

// lastRun 查询指定种类的最新作业记录。
func lastRun(t *testing.T, env *testutil.Env, kind string) domain.JobRun {
	t.Helper()
	page, err := repo.Jobs.ListPage(context.Background(), env.Deps.DB, "", 50, "")
	env.Must(err)
	for i := len(page.Items) - 1; i >= 0; i-- {
		if page.Items[i].Kind == kind {
			return page.Items[i]
		}
	}
	t.Fatalf("未找到种类为 %s 的作业记录", kind)
	return domain.JobRun{}
}

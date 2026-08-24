package service_test

import (
	"testing"
	"time"

	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

// openWindowNow 辅助：计划一个从当前时刻开始的窗口并立即开窗。
func openWindowNow(t *testing.T, env *testutil.Env, lineID string) *domain.Window {
	t.Helper()
	win, err := env.Svc.Window.PlanWindow(env.Ctx(), "dispatcher", lineID,
		env.Clock.Now(), env.Clock.Now().Add(4*time.Hour))
	if err != nil {
		t.Fatalf("制定窗口失败: %v", err)
	}
	opened, err := env.Svc.Window.OpenWindow(env.Ctx(), "dispatcher", win.ID, win.Version)
	if err != nil {
		t.Fatalf("开窗失败: %v", err)
	}
	return opened
}

// TestContinuityBoundaryExactGap 风雪时间边界（有效侧）：
// 锚点观测恰好位于开窗前 maxGap（10 分钟）处，
// 窗口内相邻观测间隔恰好等于 maxGap，关窗应判定为正常关闭。
func TestContinuityBoundaryExactGap(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-B1")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)

	gap := env.Deps.Cfg.ObsMaxGap
	// 锚点：开窗前 5 分钟（有效）。
	env.RecordObsAt(line.ID, env.Clock.Now().Add(-5*time.Minute), 5, 2000, 2)
	win := openWindowNow(t, env, line.ID)

	// 窗口内观测：相邻间隔恰好等于 maxGap（边界有效）。
	env.Clock.Add(5 * time.Minute) // 距锚点恰好 maxGap
	env.RecordObs(line.ID)
	env.Clock.Add(gap) // 距上一条恰好 maxGap
	env.RecordObs(line.ID)
	env.Clock.Add(gap) // 关窗时刻距最后一条恰好 maxGap

	closed, err := env.Svc.Window.CloseWindow(ctx, "dispatcher", win.ID, win.Version, "收车")
	env.Must(err)
	if closed.Status != domain.WindowClosed {
		t.Fatalf("恰好等于 maxGap 的间隔应视为连续有效，实际 %s（%s）", closed.Status, closed.CloseReason)
	}
}

// TestContinuityBoundaryGapExceeded 风雪时间边界（失效侧）：
// 相邻观测间隔为 maxGap+1s，超出连续性上限，关窗应判定为异常关闭，
// 且线路被标记为必须关联复检。
func TestContinuityBoundaryGapExceeded(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-B2")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)

	gap := env.Deps.Cfg.ObsMaxGap
	env.RecordObsAt(line.ID, env.Clock.Now(), 5, 2000, 2)
	win := openWindowNow(t, env, line.ID)

	// 下一条观测间隔 maxGap+1s，越过边界。
	env.Clock.Add(gap + time.Second)
	env.RecordObs(line.ID)

	closed, err := env.Svc.Window.CloseWindow(ctx, "dispatcher", win.ID, win.Version, "收车")
	env.Must(err)
	if closed.Status != domain.WindowAbnormalClosed {
		t.Fatalf("间隔越过 maxGap 应判异常关闭，实际 %s", closed.Status)
	}
	lineAfter, err := env.Svc.Line.GetLine(ctx, line.ID)
	env.Must(err)
	if lineAfter.RecheckRequired != 1 {
		t.Fatalf("异常关闭后线路应标记为必须关联复检")
	}
}

// TestLateObservationDoesNotChangeIssuedPermit 迟到气象数据不得改变已完成的复开结论：
// 许可签发后补录一条观测时间早于评估时刻的停运级数据，
// 该数据被标记为迟到，许可状态与条件快照保持不变。
func TestLateObservationDoesNotChangeIssuedPermit(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-B3")
	sections := env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)

	// 巡检封存。
	round, err := env.Svc.Inspection.CreateRound(ctx, "inspector", line.ID, domain.RoundRoutine, "")
	env.Must(err)
	for _, sec := range sections {
		if _, err := env.Svc.Inspection.AddEntry(ctx, "inspector", round.ID, sec.ID, domain.EntryPass, ""); err != nil {
			t.Fatalf("录入巡检失败: %v", err)
		}
	}
	if _, err := env.Svc.Inspection.SealRound(ctx, "inspector", round.ID, round.Version); err != nil {
		t.Fatalf("封存失败: %v", err)
	}
	// 载荷试验 + 救援确认。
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
	issuedAt := *issued.IssuedAt

	// 补录迟到数据：观测时间早于签发时刻 1 小时，风速达停运级。
	env.Clock.Add(2 * time.Hour)
	late, err := env.Svc.Weather.RecordObservation(ctx, "sensor", line.ID, service.RecordObservationInput{
		ObservedAt: issuedAt.Add(-time.Hour), WindMs: 30, VisibilityM: 100, SnowfallCm: 40, TempC: -8,
	})
	env.Must(err)
	if !late.Late {
		t.Fatalf("补录数据应标记为迟到")
	}
	// 已签发许可结论不变。
	fresh, err := env.Svc.Permit.GetPermit(ctx, issued.ID)
	env.Must(err)
	if fresh.Status != domain.PermitIssued {
		t.Fatalf("迟到数据不得改变已签发许可状态，实际 %s", fresh.Status)
	}
	if !fresh.Conditions.AllMet() || !fresh.Conditions.EvaluatedAt.Equal(issued.Conditions.EvaluatedAt) {
		t.Fatalf("迟到数据不得改变已固化的复开条件快照")
	}
}

// TestLateObservationBackfilledBeforePendingPermit 复开决策水位线须覆盖待复核结论：
// 许可处于待复核（pending）时即已固化 evaluated_at，构成不可被推翻的复开结论。
// 此时补录一条观测时间早于评估时刻、且接收时间晚于评估时刻的旧读数，
// 即便接收-观测间隔未超过迟到阈值，也应被标记为迟到，
// 不流入连续恶化等实时数据通路。
func TestLateObservationBackfilledBeforePendingPermit(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-B4")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)
	env.RecordObs(line.ID)

	// 仅做载荷试验即生成待复核许可（尚未签发，无 issued 许可存在）。
	lt, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		LoadPct: 100, Result: domain.TestPass,
	})
	env.Must(err)
	if lt.Permit == nil || lt.Permit.Status != domain.PermitPending {
		t.Fatalf("载荷试验通过应同事务生成待复核许可")
	}
	evaluatedAt := lt.Permit.Conditions.EvaluatedAt

	// 推进时间但仍在校验窗口内，随后补录旧读数：观测时间早于评估时刻 10 分钟，
	// 接收时间晚于评估时刻 1 分钟；接收-观测间隔仅 11 分钟，远低于 30 分钟阈值，
	// 故只能由"决策水位线"这条规则判定为迟到。
	env.Clock.Add(time.Minute)
	late, err := env.Svc.Weather.RecordObservation(ctx, "sensor", line.ID, service.RecordObservationInput{
		ObservedAt: evaluatedAt.Add(-10 * time.Minute), WindMs: 30, VisibilityM: 100, SnowfallCm: 40, TempC: -8,
	})
	env.Must(err)
	if !late.Late {
		t.Fatalf("待复核结论形成后补录的早于评估时刻的旧读数应标记为迟到")
	}

	// 迟到数据不得进入连续恶化统计：该停运级读数不应出现在近窗非迟到序列中。
	recent, err := repo.Observations.RecentForLine(ctx, env.Deps.DB, line.ID, evaluatedAt.Add(-time.Hour))
	env.Must(err)
	for _, o := range recent {
		if o.ID == late.ID {
			t.Fatalf("迟到观测不得进入连续恶化统计的实时数据序列")
		}
	}

	// 待复核许可结论与条件快照保持不变（迟到数据不得改变已固化结论）。
	fresh, err := env.Svc.Permit.GetPermit(ctx, lt.Permit.ID)
	env.Must(err)
	if fresh.Status != domain.PermitPending || !fresh.Conditions.EvaluatedAt.Equal(evaluatedAt) {
		t.Fatalf("迟到数据不得改变待复核许可的结论与条件快照")
	}
}

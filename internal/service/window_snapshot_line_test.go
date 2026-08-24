package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/testutil"
)

// TestWindowSnapshotIsolatesByLine 校验运营计划快照的线路归属一致性：
// 同时维护甲、乙两条线路时，为甲线制定的计划快照必须只冻结甲线的
// 支架区段与驱动站，不得混入乙线的区段与站点，开窗也不得被乙线的
// 设备状态所阻止。
//
// 复现要点：SectionRepo.ListByLine 原先遗漏 WHERE line_id=? 过滤，
// 会返回全部线路的区段；WindowService 又从“最后一个区段”反推线路号
// 去查站点，导致甲线快照混入乙线驱动站，且开窗被乙线设备故障阻止。
func TestWindowSnapshotIsolatesByLine(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()

	// 甲线：正常投入运营，设备状态正常。
	lineA := env.NewLine("RW-A")
	secsA := env.AddSections(lineA.ID, 2)
	stationsA := env.AddStations(lineA.ID)
	env.EnableRule(lineA.ID)

	// 乙线：同样投入运营，但将驱动站设备置为故障。
	lineB := env.NewLine("RW-B")
	env.AddSections(lineB.ID, 3)
	stationsB := env.AddStations(lineB.ID)
	env.EnableRule(lineB.ID)
	_, err := env.Svc.Line.UpdateStationDevice(ctx, "maintainer",
		stationsB[0].ID, domain.DeviceFault, stationsB[0].Version)
	env.Must(err)

	// 为甲线制定运营计划并冻结快照。
	start := env.Clock.Now().Add(time.Hour)
	end := start.Add(4 * time.Hour)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", lineA.ID, start, end)
	env.Must(err)

	// 快照应只冻结甲线的区段，而非甲乙合计。
	if len(win.Snapshot.Sections) != len(secsA) {
		t.Fatalf("甲线快照应冻结 %d 个区段，实际 %d（混入了其它线路的区段）",
			len(secsA), len(win.Snapshot.Sections))
	}
	wantSec := map[string]bool{}
	for _, s := range secsA {
		wantSec[s.ID] = true
	}
	for _, ss := range win.Snapshot.Sections {
		if !wantSec[ss.ID] {
			t.Fatalf("甲线快照混入了非本线路区段 %s（应仅含甲线）", ss.ID)
		}
		if ss.Seq < 1 || ss.TowerFrom == "" || ss.TowerTo == "" {
			t.Fatalf("区段快照字段异常: %+v", ss)
		}
	}

	// 快照应只冻结甲线的站点，且全部为正常状态。
	if len(win.Snapshot.Stations) != len(stationsA) {
		t.Fatalf("甲线快照应冻结 %d 个站点，实际 %d（混入了其它线路的驱动站）",
			len(stationsA), len(win.Snapshot.Stations))
	}
	wantSt := map[string]bool{}
	for _, s := range stationsA {
		wantSt[s.ID] = true
	}
	for _, ss := range win.Snapshot.Stations {
		if !wantSt[ss.ID] {
			t.Fatalf("甲线快照混入了非本线路站点 %s（应仅含甲线驱动站/迂回站）", ss.ID)
		}
		if ss.DeviceStatus != string(domain.DeviceNormal) {
			t.Fatalf("甲线设备正常，快照站点 %s 不应为 %s", ss.ID, ss.DeviceStatus)
		}
	}
	if !win.Snapshot.AllDevicesNormal() {
		t.Fatalf("甲线设备全部正常，快照应判定全部正常；被乙线设备状态污染")
	}

	// 乙线设备故障不应阻止甲线开窗。
	env.RecordObs(lineA.ID)
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version); err != nil {
		if ae, ok := apperr.As(err); ok && ae.Code == apperr.CodeRuleViolation {
			t.Fatalf("甲线开窗被乙线设备故障错误阻止: %v", err)
		}
		t.Fatalf("甲线开窗意外失败: %v", err)
	}
}

// TestSectionRepoListByLineIsolated 直接校验 SectionRepo.ListByLine
// 的线路隔离：为两条线路各建区段后，按线路查询不应返回其它线路区段。
func TestSectionRepoListByLineIsolated(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	lineA := env.NewLine("RW-A1")
	env.AddSections(lineA.ID, 2)
	lineB := env.NewLine("RW-B1")
	env.AddSections(lineB.ID, 3)

	gotA, err := repo.Sections.ListByLine(ctx, env.Deps.DB, lineA.ID)
	if err != nil {
		t.Fatalf("列出甲线区段失败: %v", err)
	}
	if len(gotA) != 2 {
		t.Fatalf("甲线应有 2 个区段，ListByLine 返回 %d", len(gotA))
	}
	for _, s := range gotA {
		if s.LineID != lineA.ID {
			t.Fatalf("甲线 ListByLine 混入了其它线路区段 %+v", s)
		}
	}
	gotB, err := repo.Sections.ListByLine(ctx, env.Deps.DB, lineB.ID)
	if err != nil {
		t.Fatalf("列出乙线区段失败: %v", err)
	}
	if len(gotB) != 3 {
		t.Fatalf("乙线应有 3 个区段，ListByLine 返回 %d", len(gotB))
	}
	for _, s := range gotB {
		if s.LineID != lineB.ID {
			t.Fatalf("乙线 ListByLine 混入了其它线路区段 %+v", s)
		}
	}
}

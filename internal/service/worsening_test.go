package service_test

import (
	"testing"
	"time"

	"sudao/internal/testutil"
)

// TestWorseningBackfillDoesNotReverseTrend 复现“补录顺序颠倒趋势”的误报：
//
// 现场先上报一条较新的风雪观测（读数较低），随后在允许的补录时限内补上一条
// 发生时间更早、读数更高的数据。两条数据均非迟到（补录在迟到阈值之内）。
// 连续恶化查询必须按“实际观测时间”排列两点：先早后晚，读数由高回落，
// 因而不构成连续上升，线路不应被报为正在恶化。
//
// 旧实现按到达顺序（seq）排列，把“先到的低读数”接“后到的高读数”误连成上升
// 趋势并误报线路正在恶化。本测试断言正确行为：查询结果为空。
func TestWorseningBackfillDoesNotReverseTrend(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-W1")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)

	// 迟到阈值 30 分钟；补录发生在 10 分钟之内，因此后补的早时刻数据非迟到。
	lateAfter := env.Deps.Cfg.ObsLateAfter
	if lateAfter <= 10*time.Minute {
		t.Fatalf("测试依赖迟到阈值 > 10 分钟，实际 %v", lateAfter)
	}

	// t0 = 08:00：现场先上报较新观测——读数较低（风 6 / 雪 3）。
	t0 := env.Clock.Now()
	env.RecordObsAt(line.ID, t0, 6, 2000, 3)

	// t1 = t0 + 10min：在允许的补录时限内，补录一条发生时间更早、读数更高的观测。
	// observed_at = t0 - 20min（早于 t0），received_at = now = t0+10min，
	// received - observed = 30min，恰好不超过 lateAfter，视为非迟到。
	env.Clock.Add(10 * time.Minute)
	earlier := t0.Add(-20 * time.Minute)
	late2 := env.RecordObsAt(line.ID, earlier, 20, 1000, 12)
	if late2.Late {
		t.Fatalf("补录数据在允许时限内应判定为非迟到，实际 late=true（迟到阈值 %v）",
			lateAfter)
	}

	// 实际观测时间升序：earlier(高读数) -> t0(低读数)，读数由高回落，不构成连续上升。
	items, err := env.Svc.Query.WorseningLines(ctx, 3, 2)
	if err != nil {
		t.Fatalf("连续恶化查询失败: %v", err)
	}
	if len(items) != 0 {
		w := items[0]
		t.Fatalf("补录顺序不应颠倒趋势：按观测时间排列读数由高回落，线路 %s 不应被报为恶化，"+
			"但查询返回 wind %.1f->%.1f / snow %.1f->%.1f（误报，按到达序 seq 排列）",
			w.LineCode, w.WindStart, w.WindEnd, w.SnowStart, w.SnowEnd)
	}
}

// TestWorseningStrictlyAscendingDetected 校验修复后正常上升趋势仍能被正确识别：
// 三条观测按观测时间升序严格上升，应被报为连续恶化。
func TestWorseningStrictlyAscendingDetected(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-W2")
	env.AddSections(line.ID, 2)
	env.AddStations(line.ID)
	env.EnableRule(line.ID)

	env.RecordObsAt(line.ID, env.Clock.Now(), 6, 2000, 3)
	env.Clock.Add(5 * time.Minute)
	env.RecordObsAt(line.ID, env.Clock.Now(), 8, 1800, 5)
	env.Clock.Add(5 * time.Minute)
	env.RecordObsAt(line.ID, env.Clock.Now(), 10, 1600, 7)

	items, err := env.Svc.Query.WorseningLines(ctx, 3, 3)
	if err != nil {
		t.Fatalf("连续恶化查询失败: %v", err)
	}
	if len(items) != 1 || items[0].LineCode != "RW-W2" {
		t.Fatalf("应识别一条连续恶化线路 RW-W2，实际 %+v", items)
	}
	if items[0].WindEnd <= items[0].WindStart || items[0].SnowEnd <= items[0].SnowStart {
		t.Fatalf("恶化线路起止读数应上升，实际 wind %.1f->%.1f snow %.1f->%.1f",
			items[0].WindStart, items[0].WindEnd, items[0].SnowStart, items[0].SnowEnd)
	}
}

package service_test

import (
	"testing"
	"time"

	"sudao/internal/testutil"
)

func TestAnnotationBug17(t *testing.T) {
	env := testutil.NewEnv(t)
	line := env.NewLine("TA17")
	now := env.Clock.Now()
	env.RecordObsAt(line.ID, now.Add(-20*time.Minute), 4, 2200, 1)
	env.RecordObsAt(line.ID, now.Add(-15*time.Minute), 6, 2000, 2)
	env.RecordObsAt(line.ID, now.Add(-10*time.Minute), 8, 1800, 3)
	env.RecordObsAt(line.ID, now.Add(-5*time.Minute), 10, 1600, 4)

	rows, err := env.Svc.Query.WorseningLines(env.Ctx(), 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("四个有效连续恶化点应形成一条结果，实际 %#v", rows)
	}
	got := rows[0]
	if got.Points != 4 || got.WindStart != 4 || got.WindEnd != 10 || got.SnowStart != 1 || got.SnowEnd != 4 {
		t.Fatalf("查询门槛不得截短时间范围内的趋势，实际 %#v", got)
	}
}

func TestAnnotationControlBug17(t *testing.T) {
	env := testutil.NewEnv(t)
	line := env.NewLine("TA17C")
	now := env.Clock.Now()
	env.RecordObsAt(line.ID, now.Add(-15*time.Minute), 5, 2100, 2)
	env.RecordObsAt(line.ID, now.Add(-10*time.Minute), 7, 1900, 3)
	env.RecordObsAt(line.ID, now.Add(-5*time.Minute), 9, 1700, 4)

	rows, err := env.Svc.Query.WorseningLines(env.Ctx(), 3, 3)
	if err != nil || len(rows) != 1 {
		t.Fatalf("恰好达到门槛的完整趋势应被报告，rows=%#v err=%v", rows, err)
	}
	got := rows[0]
	if got.Points != 3 || got.WindStart != 5 || got.WindEnd != 9 || got.SnowStart != 2 || got.SnowEnd != 4 {
		t.Fatalf("控制趋势聚合结果错误：%#v", got)
	}
}

package service_test

import (
    "testing"
    "time"
    "sudao/internal/testutil"
)

func setupWindow02(t *testing.T) (*testutil.Env, string) {
    t.Helper()
    env := testutil.NewEnv(t)
    line := env.NewLine("WIN-02")
    env.AddSections(line.ID, 2)
    env.AddStations(line.ID)
    env.EnableRule(line.ID)
    return env, line.ID
}

func TestAnnotationBug02(t *testing.T) {
    env, lineID := setupWindow02(t)
    start := testutil.BaseTime.Add(time.Hour)
    first, err := env.Svc.Window.PlanWindow(env.Ctx(), "dispatcher", lineID, start, start.Add(time.Hour))
    env.Must(err)
    second, err := env.Svc.Window.PlanWindow(env.Ctx(), "dispatcher", lineID, start.Add(time.Hour), start.Add(2*time.Hour))
    if err != nil || second == nil || first.ID == second.ID {
        t.Fatalf("相邻时间窗不应被误判为重叠: %v", err)
    }
}

func TestAnnotationControlBug02(t *testing.T) {
    env, lineID := setupWindow02(t)
    start := testutil.BaseTime.Add(3*time.Hour)
    env.Must(func() error { _, err := env.Svc.Window.PlanWindow(env.Ctx(), "dispatcher", lineID, start, start.Add(time.Hour)); return err }())
    if _, err := env.Svc.Window.PlanWindow(env.Ctx(), "dispatcher", lineID, start.Add(30*time.Minute), start.Add(90*time.Minute)); err == nil {
        t.Fatalf("真正重叠的时间窗必须被拒绝")
    }
}

package service_test

import (
	"testing"
	"time"

	"sudao/internal/domain"
	"sudao/internal/testutil"
)

func TestAnnotationBug21(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("VI21")
	e.AddSections(line.ID, 2)
	e.AddStations(line.ID)
	e.EnableRule(line.ID)

	planned, err := e.Svc.Window.PlanWindow(
		e.Ctx(), "planner", line.ID,
		e.Clock.Now().Add(time.Hour), e.Clock.Now().Add(2*time.Hour),
	)
	if err != nil {
		t.Fatalf("plan window: %v", err)
	}
	staleVersion := planned.Version
	e.RecordObs(line.ID)
	opened, err := e.Svc.Window.OpenWindow(e.Ctx(), "operator-a", planned.ID, planned.Version)
	if err != nil {
		t.Fatalf("open window: %v", err)
	}
	if opened.Version == staleVersion {
		t.Fatalf("opening did not advance version")
	}

	if _, err := e.Svc.Window.CloseWindow(e.Ctx(), "operator-b", planned.ID, staleVersion, "交接关窗"); err == nil {
		t.Fatalf("stale pre-open version unexpectedly closed an active window")
	}
	current, err := e.Svc.Window.GetWindow(e.Ctx(), planned.ID)
	if err != nil {
		t.Fatalf("get window after stale close: %v", err)
	}
	if current.Status != domain.WindowOpen {
		t.Fatalf("stale close changed window status to %s", current.Status)
	}
}

func TestAnnotationControlBug21(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("VI21C")
	e.AddSections(line.ID, 2)
	e.AddStations(line.ID)
	e.EnableRule(line.ID)

	planned, err := e.Svc.Window.PlanWindow(
		e.Ctx(), "planner", line.ID,
		e.Clock.Now().Add(time.Hour), e.Clock.Now().Add(2*time.Hour),
	)
	if err != nil {
		t.Fatalf("plan window: %v", err)
	}
	e.RecordObs(line.ID)
	opened, err := e.Svc.Window.OpenWindow(e.Ctx(), "operator-a", planned.ID, planned.Version)
	if err != nil {
		t.Fatalf("open window: %v", err)
	}
	closed, err := e.Svc.Window.CloseWindow(e.Ctx(), "operator-a", opened.ID, opened.Version, "计划关窗")
	if err != nil {
		t.Fatalf("current version close failed: %v", err)
	}
	if closed.Status != domain.WindowClosed {
		t.Fatalf("current version close status = %s, want %s", closed.Status, domain.WindowClosed)
	}
}

package service_test

import (
	"sudao/internal/domain"
	"sudao/internal/testutil"
	"testing"
	"time"
)

func TestAnnotationBug09(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT09")
	e.AddSections(line.ID, 1)
	stations := e.AddStations(line.ID)
	e.EnableRule(line.ID)
	win, err := e.Svc.Window.PlanWindow(e.Ctx(), "dispatcher", line.ID, e.Clock.Now(), e.Clock.Now().Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Svc.Line.UpdateStationDevice(e.Ctx(), "maintainer", stations[0].ID, domain.DeviceMaintenance, stations[0].Version); err != nil {
		t.Fatal(err)
	}
	e.RecordObs(line.ID)
	if _, err := e.Svc.Window.OpenWindow(e.Ctx(), "dispatcher", win.ID, win.Version); err != nil {
		t.Fatalf("old window must use its frozen normal snapshot: %v", err)
	}
}
func TestAnnotationControlBug09(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT09C")
	e.AddSections(line.ID, 1)
	stations := e.AddStations(line.ID)
	e.EnableRule(line.ID)
	if _, err := e.Svc.Line.UpdateStationDevice(e.Ctx(), "maintainer", stations[0].ID, domain.DeviceFault, stations[0].Version); err != nil {
		t.Fatal(err)
	}
	win, err := e.Svc.Window.PlanWindow(e.Ctx(), "dispatcher", line.ID, e.Clock.Now(), e.Clock.Now().Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	e.RecordObs(line.ID)
	if _, err := e.Svc.Window.OpenWindow(e.Ctx(), "dispatcher", win.ID, win.Version); err == nil {
		t.Fatalf("window planned with faulty snapshot must remain blocked")
	}
}

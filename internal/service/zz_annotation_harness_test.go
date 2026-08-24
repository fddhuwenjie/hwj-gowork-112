package service_test

import (
	"sudao/internal/domain"
	"sudao/internal/testutil"
	"testing"
	"time"
)

func TestAnnotationBug15(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT15")
	e.AddSections(line.ID, 1)
	stations := e.AddStations(line.ID)
	e.EnableRule(line.ID)
	stale := stations[0].Version
	current, err := e.Svc.Line.UpdateStationDevice(e.Ctx(), "maintainer", stations[0].ID, domain.DeviceMaintenance, stale)
	if err != nil {
		t.Fatal(err)
	}
	if current.Version == stale {
		t.Fatalf("maintenance update must advance version")
	}
	if _, err := e.Svc.Line.UpdateStationDevice(e.Ctx(), "stale-client", stations[0].ID, domain.DeviceNormal, stale); err == nil {
		t.Fatalf("stale device update must conflict")
	}
	win, err := e.Svc.Window.PlanWindow(e.Ctx(), "dispatcher", line.ID, e.Clock.Now(), e.Clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	e.RecordObs(line.ID)
	if _, err := e.Svc.Window.OpenWindow(e.Ctx(), "dispatcher", win.ID, win.Version); err == nil {
		t.Fatalf("new window must retain maintenance device snapshot")
	}
}
func TestAnnotationControlBug15(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT15C")
	e.AddSections(line.ID, 1)
	stations := e.AddStations(line.ID)
	updated, err := e.Svc.Line.UpdateStationDevice(e.Ctx(), "maintainer", stations[0].ID, domain.DeviceMaintenance, stations[0].Version)
	if err != nil || updated.DeviceStatus != domain.DeviceMaintenance {
		t.Fatalf("current version update should pass: %#v %v", updated, err)
	}
}

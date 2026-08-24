package service_test

import (
	"testing"
	"time"

	"sudao/internal/testutil"
)

func TestAnnotationBug20(t *testing.T) {
	e := testutil.NewEnv(t)
	lineA := e.NewLine("CE20A")
	sectionsA := e.AddSections(lineA.ID, 1)
	stationsA := e.AddStations(lineA.ID)
	e.EnableRule(lineA.ID)

	lineB := e.NewLine("CE20B")
	e.AddSections(lineB.ID, 2)
	e.AddStations(lineB.ID)

	window, err := e.Svc.Window.PlanWindow(
		e.Ctx(), "dispatcher", lineA.ID,
		e.Clock.Now().Add(time.Hour), e.Clock.Now().Add(2*time.Hour),
	)
	if err != nil {
		t.Fatalf("plan line A window: %v", err)
	}
	if len(window.Snapshot.Sections) != len(sectionsA) {
		t.Fatalf("line A snapshot contains %d sections, want %d", len(window.Snapshot.Sections), len(sectionsA))
	}
	if len(window.Snapshot.Stations) != len(stationsA) {
		t.Fatalf("line A snapshot contains %d stations, want %d", len(window.Snapshot.Stations), len(stationsA))
	}
	if window.Snapshot.Sections[0].ID != sectionsA[0].ID {
		t.Fatalf("line A snapshot contains foreign section %s", window.Snapshot.Sections[0].ID)
	}
	wantStations := map[string]bool{}
	for _, station := range stationsA {
		wantStations[station.ID] = true
	}
	for _, station := range window.Snapshot.Stations {
		if !wantStations[station.ID] {
			t.Fatalf("line A snapshot contains foreign station %s", station.ID)
		}
	}
}

func TestAnnotationControlBug20(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("CE20C")
	sections := e.AddSections(line.ID, 2)
	stations := e.AddStations(line.ID)
	e.EnableRule(line.ID)

	window, err := e.Svc.Window.PlanWindow(
		e.Ctx(), "dispatcher", line.ID,
		e.Clock.Now().Add(time.Hour), e.Clock.Now().Add(2*time.Hour),
	)
	if err != nil {
		t.Fatalf("plan single-line window: %v", err)
	}
	if len(window.Snapshot.Sections) != len(sections) || len(window.Snapshot.Stations) != len(stations) {
		t.Fatalf("single-line snapshot lost local topology: sections=%d stations=%d", len(window.Snapshot.Sections), len(window.Snapshot.Stations))
	}
}

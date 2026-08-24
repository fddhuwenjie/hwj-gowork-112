package service_test

import (
	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/testutil"
	"testing"
	"time"
)

func TestAnnotationBug05(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT05")
	decisionAt := e.Clock.Now()
	result, err := e.Svc.LoadTest.RecordLoadTest(e.Ctx(), "tester", line.ID, service.RecordLoadTestInput{LoadPct: 80, Result: domain.TestPass})
	if err != nil || result.Permit == nil {
		t.Fatalf("create decision snapshot: %v", err)
	}
	e.Clock.Add(5 * time.Minute)
	obs, err := e.Svc.Weather.RecordObservation(e.Ctx(), "station", line.ID, service.RecordObservationInput{ObservedAt: decisionAt.Add(-time.Minute), WindMs: 6, VisibilityM: 1800, SnowfallCm: 3, TempC: -4})
	if err != nil {
		t.Fatal(err)
	}
	if !obs.Late {
		t.Fatalf("observation before pending permit decision must be late")
	}
}
func TestAnnotationControlBug05(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT05C")
	decisionAt := e.Clock.Now()
	result, err := e.Svc.LoadTest.RecordLoadTest(e.Ctx(), "tester", line.ID, service.RecordLoadTestInput{LoadPct: 80, Result: domain.TestPass})
	if err != nil || result.Permit == nil {
		t.Fatalf("create decision snapshot: %v", err)
	}
	e.Clock.Add(5 * time.Minute)
	obs, err := e.Svc.Weather.RecordObservation(e.Ctx(), "station", line.ID, service.RecordObservationInput{ObservedAt: decisionAt.Add(time.Minute), WindMs: 6, VisibilityM: 1800, SnowfallCm: 3, TempC: -4})
	if err != nil {
		t.Fatal(err)
	}
	if obs.Late {
		t.Fatalf("observation after decision watermark should remain current")
	}
}

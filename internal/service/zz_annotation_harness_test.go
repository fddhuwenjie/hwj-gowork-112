package service_test

import (
	"testing"
	"time"

	"sudao/internal/testutil"
)

func TestAnnotationBug23(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("TM23")
	e.EnableRule(line.ID)
	now := e.Clock.Now()

	e.RecordObsAt(line.ID, now.Add(-time.Minute), 6, 1900, 3)
	e.RecordObsAt(line.ID, now.Add(-2*time.Minute), 7, 1800, 4)

	rows, err := e.Svc.Query.WorseningLines(e.Ctx(), 2, 2)
	e.Must(err)
	if len(rows) != 0 {
		t.Fatalf("event-time decline must not be reported as worsening: %#v", rows)
	}
}

func TestAnnotationControlBug23(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("TM23C")
	e.EnableRule(line.ID)
	now := e.Clock.Now()

	e.RecordObsAt(line.ID, now.Add(-2*time.Minute), 5, 2000, 2)
	e.RecordObsAt(line.ID, now.Add(-time.Minute), 6, 1900, 3)

	rows, err := e.Svc.Query.WorseningLines(e.Ctx(), 2, 2)
	e.Must(err)
	if len(rows) != 1 || rows[0].WindStart != 5 || rows[0].WindEnd != 6 ||
		rows[0].SnowStart != 2 || rows[0].SnowEnd != 3 {
		t.Fatalf("chronological worsening should retain ordered endpoints: %#v", rows)
	}
}


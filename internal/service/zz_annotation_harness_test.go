package service_test

import (
	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/testutil"
	"testing"
)

func TestAnnotationBug12(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT12")
	result, err := e.Svc.LoadTest.RecordLoadTest(e.Ctx(), "tester", line.ID, service.RecordLoadTestInput{LoadPct: 80, Result: domain.TestPass})
	if err != nil || result.Permit == nil {
		t.Fatalf("create pending permit: %v", err)
	}
	gaps, err := e.Svc.Query.ReopenGaps(e.Ctx(), "")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, gap := range gaps {
		if gap.LineID == line.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("line must appear once in reopen gaps, got %d: %#v", count, gaps)
	}
}
func TestAnnotationControlBug12(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT12C")
	gaps, err := e.Svc.Query.ReopenGaps(e.Ctx(), line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 1 || gaps[0].LineID != line.ID {
		t.Fatalf("single-line query should remain singular: %#v", gaps)
	}
}

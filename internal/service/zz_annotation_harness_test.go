package service_test

import (
	"sudao/internal/testutil"
	"testing"
)

func TestAnnotationBug04(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT04")
	first, err := e.Svc.Rescue.CreatePlan(e.Ctx(), "dispatcher", line.ID, "第一版预案", []string{"一队"})
	if err != nil {
		t.Fatal(err)
	}
	first, err = e.Svc.Rescue.ActivatePlan(e.Ctx(), "dispatcher", first.ID, first.Version)
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.Svc.Rescue.CreatePlan(e.Ctx(), "dispatcher", line.ID, "第二版预案", []string{"二队"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Svc.Rescue.ActivatePlan(e.Ctx(), "dispatcher", second.ID, second.Version+9); err == nil {
		t.Fatalf("stale activation must fail")
	}
	if _, err := e.Svc.Rescue.ConfirmPlan(e.Ctx(), "dispatcher", first.ID, "队长", "仍按原预案值守"); err != nil {
		t.Fatalf("failed switch must preserve old active plan: %v", err)
	}
}
func TestAnnotationControlBug04(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT04C")
	first, _ := e.Svc.Rescue.CreatePlan(e.Ctx(), "dispatcher", line.ID, "第一版", []string{"一队"})
	if _, err := e.Svc.Rescue.ActivatePlan(e.Ctx(), "dispatcher", first.ID, first.Version); err != nil {
		t.Fatal(err)
	}
	second, _ := e.Svc.Rescue.CreatePlan(e.Ctx(), "dispatcher", line.ID, "第二版", []string{"二队"})
	second, err := e.Svc.Rescue.ActivatePlan(e.Ctx(), "dispatcher", second.ID, second.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Svc.Rescue.ConfirmPlan(e.Ctx(), "dispatcher", second.ID, "队长", "资源就位"); err != nil {
		t.Fatalf("valid switch should allow confirmation: %v", err)
	}
}

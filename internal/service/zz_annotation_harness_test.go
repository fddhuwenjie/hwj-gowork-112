package service_test

import (
	"testing"

	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

func ruleInputBug22(maxLoad float64) service.CreateRuleInput {
	return service.CreateRuleInput{
		WindWarnMs: 12, WindStopMs: 17,
		VisibilityWarnM: 800, VisibilityStopM: 300,
		SnowfallWarnCm: 10, SnowfallStopCm: 25,
		MaxLoadPct: maxLoad,
	}
}

func TestAnnotationBug22(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT22")
	active := e.EnableRule(line.ID)

	if _, err := e.Svc.Rule.EnableRule(e.Ctx(), "dispatcher", active.ID, active.Version); err == nil {
		t.Fatalf("repeated enable of the active rule must be rejected")
	}
	current, err := e.Svc.Rule.EnabledRule(e.Ctx(), line.ID)
	if err != nil {
		t.Fatalf("failed repeated enable must preserve the active rule: %v", err)
	}
	if current.ID != active.ID || current.Status != domain.RuleEnabled {
		t.Fatalf("active rule changed after rejected operation: %#v", current)
	}
}

func TestAnnotationControlBug22(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("AT22C")
	first := e.EnableRule(line.ID)
	draft, err := e.Svc.Rule.CreateRule(e.Ctx(), "dispatcher", line.ID, ruleInputBug22(90))
	e.Must(err)
	enabled, err := e.Svc.Rule.EnableRule(e.Ctx(), "dispatcher", draft.ID, draft.Version)
	e.Must(err)
	current, err := e.Svc.Rule.EnabledRule(e.Ctx(), line.ID)
	e.Must(err)
	if current.ID != enabled.ID || current.ID == first.ID || current.Status != domain.RuleEnabled {
		t.Fatalf("new draft should replace the previous active rule: %#v", current)
	}
}


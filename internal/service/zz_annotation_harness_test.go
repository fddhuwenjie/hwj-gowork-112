package service_test

import (
	"testing"
	"time"

	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

func TestAnnotationBug32(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("ST32A")
	sections := e.AddSections(line.ID, 1)
	retired, err := e.Svc.Line.UpdateSection(e.Ctx(), "maintainer", sections[0].ID, service.UpdateSectionInput{
		Status: domain.SectionDecommission, Version: sections[0].Version,
	})
	e.Must(err)

	risk := 5
	updated, err := e.Svc.Line.UpdateSection(e.Ctx(), "maintainer", retired.ID, service.UpdateSectionInput{
		BaseRisk: &risk, Version: retired.Version,
	})
	e.Must(err)
	order, createErr := e.Svc.WorkOrder.CreateWorkOrder(e.Ctx(), "planner", line.ID, service.CreateWorkOrderInput{
		Title: "退役区段检修", SectionIDs: []string{retired.ID}, Crew: "一班", DeadlineAt: e.Clock.Now().Add(time.Hour),
	})
	if createErr == nil || order != nil {
		t.Fatalf("risk-only edit must not make a retired section serviceable: %#v %v", order, createErr)
	}
	page, listErr := e.Svc.Line.ListSections(e.Ctx(), line.ID, "", 10)
	if listErr != nil || len(page.Items) != 1 || updated.Status != domain.SectionDecommission || page.Items[0].Status != domain.SectionDecommission {
		t.Fatalf("retired status must survive risk edit: updated=%#v listed=%#v err=%v", updated, page.Items, listErr)
	}
}

func TestAnnotationControlBug32(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("ST32B")
	sections := e.AddSections(line.ID, 1)
	risk := 5
	updated, err := e.Svc.Line.UpdateSection(e.Ctx(), "maintainer", sections[0].ID, service.UpdateSectionInput{
		BaseRisk: &risk, Version: sections[0].Version,
	})
	if err != nil || updated == nil || updated.Status != domain.SectionNormal || updated.BaseRisk != risk {
		t.Fatalf("risk-only edit on normal section should preserve status: %#v %v", updated, err)
	}
}

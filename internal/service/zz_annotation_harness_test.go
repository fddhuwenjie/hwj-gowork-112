package service_test

import (
	"io"
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/jobs"
	"sudao/internal/logx"
	"sudao/internal/testutil"
)

func TestAnnotationBug31(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("ST31A")
	e.AddSections(line.ID, 2)
	e.AddStations(line.ID)
	e.EnableRule(line.ID)
	e.RecordObs(line.ID)

	start := e.Clock.Now().Add(-2 * time.Hour)
	end := e.Clock.Now().Add(-time.Hour)
	planned, err := e.Svc.Window.PlanWindow(e.Ctx(), "dispatcher", line.ID, start, end)
	e.Must(err)
	scheduler := jobs.NewSchedulerWithWorkers(e.Deps.DB, e.Clock, e.Deps.Cfg,
		logx.NewTo(io.Discard, 0), e.Svc, e.Deps)
	e.Must(scheduler.Enqueue(e.Ctx(), jobs.KindWindowExpiry))
	e.Must(scheduler.ProcessDue(e.Ctx(), 10))
	cancelled, err := e.Svc.Window.GetWindow(e.Ctx(), planned.ID)
	e.Must(err)
	if cancelled.Status != domain.WindowCancelled {
		t.Fatalf("expired unopened window must be cancelled before replay: %#v", cancelled)
	}

	reopened, openErr := e.Svc.Window.OpenWindow(e.Ctx(), "offline-terminal", cancelled.ID, cancelled.Version)
	if openErr == nil {
		t.Errorf("late open request for a cancelled window must be rejected")
	} else if ae, ok := apperr.As(openErr); !ok || ae.Code != apperr.CodeStateConflict {
		t.Errorf("late open request must return state conflict, got %v", openErr)
	}
	if reopened != nil {
		t.Errorf("rejected late request must not return a reopened window: %#v", reopened)
	}
	fresh, err := e.Svc.Window.GetWindow(e.Ctx(), cancelled.ID)
	e.Must(err)
	if fresh.Status != domain.WindowCancelled || fresh.Version != cancelled.Version || fresh.OpenedAt != nil {
		t.Errorf("rejected late request must preserve cancelled state: %#v", fresh)
	}
	replacement, planErr := e.Svc.Window.PlanWindow(e.Ctx(), "dispatcher", line.ID, start, end)
	if planErr != nil || replacement == nil || replacement.Status != domain.WindowPlanned {
		t.Errorf("cancelled history must not block a replacement plan: %#v %v", replacement, planErr)
	}
}

func TestAnnotationControlBug31(t *testing.T) {
	e := testutil.NewEnv(t)
	line := e.NewLine("ST31B")
	e.AddSections(line.ID, 2)
	e.AddStations(line.ID)
	e.EnableRule(line.ID)
	e.RecordObs(line.ID)

	planned, err := e.Svc.Window.PlanWindow(e.Ctx(), "dispatcher", line.ID,
		e.Clock.Now().Add(time.Hour), e.Clock.Now().Add(3*time.Hour))
	e.Must(err)
	opened, err := e.Svc.Window.OpenWindow(e.Ctx(), "dispatcher", planned.ID, planned.Version)
	if err != nil || opened == nil || opened.Status != domain.WindowOpen {
		t.Fatalf("current planned window should open normally: %#v %v", opened, err)
	}
}

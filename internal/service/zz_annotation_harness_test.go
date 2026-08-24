package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/testutil"
)

func TestAnnotationBug16(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("AT16-A")
	env.AddSections(line.ID, 1)

	result, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		WorkOrderID: "wo-missing-at16",
		LoadPct: 100,
		Result: domain.TestPass,
	})
	appErr, ok := apperr.As(err)
	if !ok || appErr.Code != apperr.CodeValidation || result != nil {
		t.Fatalf("不存在的工单必须拒绝载荷试验，result=%#v err=%v", result, err)
	}

	tests, err := env.Svc.LoadTest.ListLoadTests(ctx, line.ID, "", 20)
	env.Must(err)
	if len(tests.Items) != 0 {
		t.Fatalf("失败操作不得留下孤立载荷试验，实际 %d 条", len(tests.Items))
	}
	permits, err := env.Svc.Permit.ListPermits(ctx, line.ID, "", 20, "")
	env.Must(err)
	if len(permits.Items) != 0 {
		t.Fatalf("失败操作不得留下复开许可，实际 %d 条", len(permits.Items))
	}
}

func TestAnnotationControlBug16(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("AT16-C")
	sections := env.AddSections(line.ID, 1)
	order, err := env.Svc.WorkOrder.CreateWorkOrder(ctx, "maintainer", line.ID, service.CreateWorkOrderInput{
		Title: "同线路检修",
		SectionIDs: []string{sections[0].ID},
		Crew: "检修二班",
		DeadlineAt: env.Clock.Now().Add(4 * time.Hour),
	})
	env.Must(err)

	result, err := env.Svc.LoadTest.RecordLoadTest(ctx, "tester", line.ID, service.RecordLoadTestInput{
		WorkOrderID: order.ID,
		LoadPct: 100,
		Result: domain.TestPass,
	})
	if err != nil || result == nil || result.Permit == nil {
		t.Fatalf("有效关联应同时登记试验与许可，result=%#v err=%v", result, err)
	}
	tests, err := env.Svc.LoadTest.ListLoadTests(ctx, line.ID, "", 20)
	env.Must(err)
	permits, err := env.Svc.Permit.ListPermits(ctx, line.ID, "", 20, "")
	env.Must(err)
	if len(tests.Items) != 1 || len(permits.Items) != 1 || permits.Items[0].LoadTestID != tests.Items[0].ID {
		t.Fatalf("有效关联持久化不完整，tests=%#v permits=%#v", tests.Items, permits.Items)
	}
}

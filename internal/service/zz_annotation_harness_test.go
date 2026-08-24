package service_test

import (
	"testing"
	"time"

	"sudao/internal/domain"
	"sudao/internal/testutil"
)

func recordAnomalyRound18(t *testing.T, env *testutil.Env, lineID, sectionID string) {
	t.Helper()
	round, err := env.Svc.Inspection.CreateRound(env.Ctx(), "inspector", lineID, domain.RoundRoutine, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Svc.Inspection.AddEntry(env.Ctx(), "inspector", round.ID, sectionID, domain.EntryAnomaly, "复核异常"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Svc.Inspection.SealRound(env.Ctx(), "inspector", round.ID, round.Version); err != nil {
		t.Fatal(err)
	}
}

func TestAnnotationBug18(t *testing.T) {
	env := testutil.NewEnv(t)
	line := env.NewLine("DQ18")
	section := env.AddSections(line.ID, 1)[0]
	recordAnomalyRound18(t, env, line.ID, section.ID)
	env.Clock.Add(time.Minute)
	recordAnomalyRound18(t, env, line.ID, section.ID)

	items, err := env.Svc.Query.SectionRisk(env.Ctx(), line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].SectionID != section.ID {
		t.Fatalf("风险查询缺少目标区段：%#v", items)
	}
	if items[0].AnomalyCount != 2 || items[0].Score != 60 {
		t.Fatalf("多轮历史异常必须累计，实际 %#v", items[0])
	}
}

func TestAnnotationControlBug18(t *testing.T) {
	env := testutil.NewEnv(t)
	line := env.NewLine("DQ18C")
	section := env.AddSections(line.ID, 1)[0]
	recordAnomalyRound18(t, env, line.ID, section.ID)

	items, err := env.Svc.Query.SectionRisk(env.Ctx(), line.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("单轮异常风险查询失败，items=%#v err=%v", items, err)
	}
	if items[0].AnomalyCount != 1 || items[0].Score != 40 {
		t.Fatalf("单轮异常应正常计分，实际 %#v", items[0])
	}
}

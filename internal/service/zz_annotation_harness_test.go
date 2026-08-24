package service_test

import (
    "testing"

    "sudao/internal/testutil"
)

func TestAnnotationBug01(t *testing.T) {
    env := testutil.NewEnv(t)
    line := env.NewLine("REL-01")
    env.AddSections(line.ID, 2)
    issue, err := env.Svc.Shutdown.IssueCommand(env.Ctx(), "dispatcher", line.ID, "rel-01", "风雪停运")
    env.Must(err)
    if _, err := env.Svc.Shutdown.ReleaseLockout(env.Ctx(), "dispatcher", issue.Lockout.ID); err != nil {
        t.Fatalf("首次解除封锁失败: %v", err)
    }
    if _, err := env.Svc.Shutdown.ReleaseLockout(env.Ctx(), "dispatcher", issue.Lockout.ID); err == nil {
        t.Fatalf("重复解除已释放封锁应返回状态冲突")
    }
}

func TestAnnotationControlBug01(t *testing.T) {
    env := testutil.NewEnv(t)
    line := env.NewLine("REL-CTL-01")
    env.AddSections(line.ID, 1)
    issue, err := env.Svc.Shutdown.IssueCommand(env.Ctx(), "dispatcher", line.ID, "rel-ctl-01", "检修")
    env.Must(err)
    released, err := env.Svc.Shutdown.ReleaseLockout(env.Ctx(), "dispatcher", issue.Lockout.ID)
    env.Must(err)
    if released.Active {
        t.Fatalf("首次解除后封锁必须为非活动")
    }
}

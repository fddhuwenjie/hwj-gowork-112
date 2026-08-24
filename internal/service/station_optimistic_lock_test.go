package service_test

import (
	"testing"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/testutil"
)

// TestStationDeviceOptimisticLock 校验站点设备状态变更的乐观锁：
// 持有旧版本号的写入必须被拒绝（VERSION_CONFLICT），而非静默接受陈旧写入。
//
// 复现报告场景：检修端把驱动站标记为检修中（版本递增）后，仍持有旧版本的值班员
// 把设备改回正常，系统本应拒绝。修复前 service 层用重新读到的当前版本覆盖了
// 客户端令牌，导致陈旧写入无条件成功，污染后续窗口快照冻结的设备状态。
func TestStationDeviceOptimisticLock(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-ST1")
	stations := env.AddStations(line.ID)
	drive := stations[0] // 驱动站，初始 normal / version 1

	// 检修端：normal -> maintenance，成功，版本号递增。
	maint, err := env.Svc.Line.UpdateStationDevice(ctx, "maintainer", drive.ID, domain.DeviceMaintenance, drive.Version)
	env.Must(err)
	if maint.Version != drive.Version+1 {
		t.Fatalf("检修端写入应递增版本号: 期望 %d 实际 %d", drive.Version+1, maint.Version)
	}

	// 仍持有旧版本（drive.Version）的值班员把设备改回正常：必须冲突，不得接受陈旧写入。
	_, err = env.Svc.Line.UpdateStationDevice(ctx, "operator", drive.ID, domain.DeviceNormal, drive.Version)
	assertCode(t, err, apperr.CodeVersionConflict)

	// 用最新版本号写入应成功，版本号继续递增。
	normal, err := env.Svc.Line.UpdateStationDevice(ctx, "operator", drive.ID, domain.DeviceNormal, maint.Version)
	env.Must(err)
	if normal.Version != maint.Version+1 {
		t.Fatalf("最新版本号写入应递增版本号: 期望 %d 实际 %d", maint.Version+1, normal.Version)
	}
}

// TestStationStaleWriteDoesNotPoisonWindowSnapshot 端到端验证修复后的隔离效果：
// 检修端标记检修中后，旧版本改回正常的陈旧写入被拒绝，因此新运营窗口冻结到的
// 仍是检修中状态，开窗因快照存在非正常设备而被禁止——而非冻结错误的正常状态并开窗。
func TestStationStaleWriteDoesNotPoisonWindowSnapshot(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := env.Ctx()
	line := env.NewLine("RW-ST2")
	env.AddSections(line.ID, 1)
	stations := env.AddStations(line.ID)
	env.EnableRule(line.ID)
	drive := stations[0]

	// 检修端标记驱动站为检修中。
	maint, err := env.Svc.Line.UpdateStationDevice(ctx, "maintainer", drive.ID, domain.DeviceMaintenance, drive.Version)
	env.Must(err)

	// 旧版本值班员企图改回正常：必须被乐观锁拒绝。
	_, err = env.Svc.Line.UpdateStationDevice(ctx, "operator", drive.ID, domain.DeviceNormal, drive.Version)
	assertCode(t, err, apperr.CodeVersionConflict)

	// 数据库中设备状态应仍为检修中（陈旧写入未被接受）。
	cur, err := repo.Stations.Get(ctx, env.Deps.DB, drive.ID)
	env.Must(err)
	if cur.DeviceStatus != domain.DeviceMaintenance {
		t.Fatalf("陈旧写入被拒绝后设备状态应仍为检修中，实际 %s", cur.DeviceStatus)
	}
	// 版本号不应被失败的写入递增。
	if cur.Version != maint.Version {
		t.Fatalf("失败写入不应改变版本号: 期望 %d 实际 %d", maint.Version, cur.Version)
	}

	// 此后制定运营窗口：冻结到的应是检修中状态，开窗必须被禁止。
	start := env.Clock.Now().Add(time.Hour)
	win, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID, start, start.Add(2*time.Hour))
	env.Must(err)
	if win.Snapshot.AllDevicesNormal() {
		t.Fatalf("快照不应为全部正常——驱动站仍处于检修中")
	}
	// 开窗前补一条有效气象锚点，隔离"设备状态"这一变量。
	env.RecordObsAt(line.ID, env.Clock.Now(), 5, 2000, 2)
	_, err = env.Svc.Window.OpenWindow(ctx, "dispatcher", win.ID, win.Version)
	assertCode(t, err, apperr.CodeRuleViolation)

	// 恢复正常后，新窗口冻结到正常状态且可正常开窗。
	normal, err := env.Svc.Line.UpdateStationDevice(ctx, "maintainer", drive.ID, domain.DeviceNormal, cur.Version)
	env.Must(err)
	env.RecordObsAt(line.ID, env.Clock.Now(), 5, 2000, 2)
	win2, err := env.Svc.Window.PlanWindow(ctx, "dispatcher", line.ID,
		start.Add(4*time.Hour), start.Add(6*time.Hour))
	env.Must(err)
	if !win2.Snapshot.AllDevicesNormal() {
		t.Fatalf("设备恢复正常后快照应全部正常")
	}
	_ = normal
	if _, err := env.Svc.Window.OpenWindow(ctx, "dispatcher", win2.ID, win2.Version); err != nil {
		t.Fatalf("设备恢复正常后应可开窗: %v", err)
	}
}

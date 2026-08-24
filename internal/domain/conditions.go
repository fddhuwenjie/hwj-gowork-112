package domain

import "time"

// PermitConditions 为复开许可的复核条件快照。
// 快照在复核/许可生成时刻固化，迟到气象数据不得改变已完成的结论。
type PermitConditions struct {
	EvaluatedAt      time.Time `json:"evaluated_at"`
	LockoutClear     bool      `json:"lockout_clear"`     // 无活动停运封锁
	WorkOrdersClear  bool      `json:"work_orders_clear"` // 无未完成检修工单
	InspectionSealed bool      `json:"inspection_sealed"` // 最新巡检轮次已封存
	RecheckSatisfied bool      `json:"recheck_satisfied"` // 异常关闭后的关联复检已完成
	LoadTestPassed   bool      `json:"load_test_passed"`  // 载荷试验通过
	RescueConfirmed  bool      `json:"rescue_confirmed"`  // 救援资源已确认
	// Gaps 为未满足条件的中文缺口描述，供复开条件缺口查询直接展示。
	Gaps []string `json:"gaps"`
}

// AllMet 判断全部复开条件是否满足。
func (c PermitConditions) AllMet() bool {
	return c.LockoutClear && c.WorkOrdersClear && c.InspectionSealed &&
		c.RecheckSatisfied && c.LoadTestPassed && c.RescueConfirmed
}

// BuildGaps 按各条件布尔值生成中文缺口列表。
func BuildGaps(c *PermitConditions) {
	gaps := []string{}
	if !c.LockoutClear {
		gaps = append(gaps, "存在活动停运封锁，须先解除封锁")
	}
	if !c.WorkOrdersClear {
		gaps = append(gaps, "存在未完成检修工单")
	}
	if !c.InspectionSealed {
		gaps = append(gaps, "钢索巡检轮次未封存")
	}
	if !c.RecheckSatisfied {
		gaps = append(gaps, "异常关闭后尚未完成关联复检轮次")
	}
	if !c.LoadTestPassed {
		gaps = append(gaps, "载荷试验未通过或未达到规定载荷")
	}
	if !c.RescueConfirmed {
		gaps = append(gaps, "救援预案资源未确认")
	}
	c.Gaps = gaps
}

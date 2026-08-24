package domain

import "sudao/internal/apperr"

// 状态转换表：key 为当前状态，value 为允许迁移到的目标状态集合。
// 该表与 docs/state-machine.md 保持一致，是所有状态变更的唯一权威来源。

var lineTransitions = map[LineStatus]map[LineStatus]bool{
	LineDraft:     {LineActive: true},
	LineActive:    {LineSuspended: true},
	LineSuspended: {LineActive: true},
}

var ruleTransitions = map[RuleStatus]map[RuleStatus]bool{
	RuleDraft:    {RuleEnabled: true},
	RuleEnabled:  {RuleDisabled: true},
	RuleDisabled: {},
}

var windowTransitions = map[WindowStatus]map[WindowStatus]bool{
	WindowPlanned:        {WindowOpen: true, WindowCancelled: true},
	WindowOpen:           {WindowClosed: true, WindowAbnormalClosed: true},
	WindowClosed:         {},
	WindowAbnormalClosed: {},
	WindowCancelled:      {},
}

var orderTransitions = map[WorkOrderStatus]map[WorkOrderStatus]bool{
	OrderIsolated:   {OrderInProgress: true, OrderDone: true, OrderTimeout: true, OrderCancelled: true},
	OrderInProgress: {OrderDone: true, OrderTimeout: true},
	OrderDone:       {},
	OrderTimeout:    {},
	OrderCancelled:  {},
}

var roundTransitions = map[RoundStatus]map[RoundStatus]bool{
	RoundOpen:   {RoundSealed: true},
	RoundSealed: {},
}

var permitTransitions = map[PermitStatus]map[PermitStatus]bool{
	PermitPending:  {PermitIssued: true, PermitRejected: true, PermitExpired: true},
	PermitIssued:   {PermitExpired: true},
	PermitExpired:  {},
	PermitRejected: {},
}

// CanTransition 通用状态机校验：from 是否允许迁移到 to。
// allowed 为该实体的状态转换表，entity 与 id 仅用于错误信息。
func CanTransition[S ~string](entity, id string, allowed map[S]map[S]bool, from, to S) error {
	if from == to {
		return apperr.StateConflictf("%s %s 已处于状态 %s，禁止原地转换", entity, id, from)
	}
	targets, ok := allowed[from]
	if !ok || !targets[to] {
		return apperr.StateConflictf("%s %s 不允许从 %s 转换为 %s", entity, id, from, to)
	}
	return nil
}

// CheckLineTransition 校验线路状态转换。
func CheckLineTransition(id string, from, to LineStatus) error {
	return CanTransition("线路", id, lineTransitions, from, to)
}

// CheckRuleTransition 校验风雪规则状态转换。
func CheckRuleTransition(id string, from, to RuleStatus) error {
	return CanTransition("风雪规则", id, ruleTransitions, from, to)
}

// CheckWindowTransition 校验运行窗口状态转换。
func CheckWindowTransition(id string, from, to WindowStatus) error {
	return CanTransition("运行窗口", id, windowTransitions, from, to)
}

// CheckOrderTransition 校验检修工单状态转换。
func CheckOrderTransition(id string, from, to WorkOrderStatus) error {
	return CanTransition("检修工单", id, orderTransitions, from, to)
}

// CheckRoundTransition 校验巡检轮次状态转换。
func CheckRoundTransition(id string, from, to RoundStatus) error {
	return CanTransition("巡检轮次", id, roundTransitions, from, to)
}

// CheckPermitTransition 校验复开许可状态转换。
func CheckPermitTransition(id string, from, to PermitStatus) error {
	return CanTransition("复开许可", id, permitTransitions, from, to)
}

// IsOrderOpen 判断工单是否仍处于占用资源的活动状态。
func IsOrderOpen(s WorkOrderStatus) bool {
	return s == OrderIsolated || s == OrderInProgress || s == OrderTimeout
}

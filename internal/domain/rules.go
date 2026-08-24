package domain

import (
	"time"

	"sudao/internal/apperr"
)

// WindLevel 为按风雪规则对单次观测判定的等级。
type WindLevel string

const (
	LevelNormal WindLevel = "normal" // 正常
	LevelWarn   WindLevel = "warn"   // 预警级
	LevelStop   WindLevel = "stop"   // 停运级
)

// EvaluateObservation 按规则版本阈值评估一次观测的风雪等级。
// 风速向上超标、能见度向下超标、积雪向上超标，任一达到停运阈值即停运级。
func EvaluateObservation(rule RuleVersion, obs Observation) WindLevel {
	if obs.WindMs >= rule.WindStopMs ||
		obs.VisibilityM <= rule.VisibilityStopM ||
		obs.SnowfallCm >= rule.SnowfallStopCm {
		return LevelStop
	}
	if obs.WindMs >= rule.WindWarnMs ||
		obs.VisibilityM <= rule.VisibilityWarnM ||
		obs.SnowfallCm >= rule.SnowfallWarnCm {
		return LevelWarn
	}
	return LevelNormal
}

// ContinuityReport 描述窗口内观测连续性校验结果。
type ContinuityReport struct {
	OK          bool       `json:"ok"`
	Reason      string     `json:"reason,omitempty"`
	AnchorAt    *time.Time `json:"anchor_at,omitempty"`
	LastAt      *time.Time `json:"last_at,omitempty"`
	MaxGapFound float64    `json:"max_gap_seconds"`
}

// CheckContinuity 校验观测序列在窗口 [start,end] 内是否连续有效。
// 规则（maxGap 为允许的最大观测间隔）：
//  1. 必须存在锚点：最后一条 observed_at <= start 的观测，且 start-锚点 <= maxGap；
//  2. 相邻观测间隔不得超过 maxGap（等于 maxGap 视为有效边界）；
//  3. 窗口结束时刻距最后一条观测不得超过 maxGap。
//
// times 必须按 observed_at 升序且不包含迟到数据影响已关闭窗口的结论——
// 调用方负责传入评估时刻已知的观测时间序列。
func CheckContinuity(times []time.Time, start, end time.Time, maxGap time.Duration) ContinuityReport {
	if end.Before(start) {
		return ContinuityReport{OK: false, Reason: "窗口结束时间早于开始时间"}
	}
	// 寻找锚点：observed_at <= start 的最后一条。
	anchorIdx := -1
	for i, t := range times {
		if !t.After(start) {
			anchorIdx = i
		}
	}
	if anchorIdx < 0 {
		return ContinuityReport{OK: false, Reason: "窗口起点缺少有效气象锚点观测"}
	}
	anchor := times[anchorIdx]
	if start.Sub(anchor) > maxGap {
		return ContinuityReport{OK: false, Reason: "窗口起点气象锚点已过期", AnchorAt: &anchor}
	}
	prev := anchor
	maxGapFound := start.Sub(anchor).Seconds()
	for i := anchorIdx + 1; i < len(times); i++ {
		t := times[i]
		if t.After(end) {
			break
		}
		if !t.After(prev) {
			continue
		}
		gap := t.Sub(prev)
		if gap.Seconds() > maxGapFound {
			maxGapFound = gap.Seconds()
		}
		if gap > maxGap {
			last := prev
			return ContinuityReport{
				OK: false, Reason: "窗口内气象观测间隔超限",
				AnchorAt: &anchor, LastAt: &last, MaxGapFound: maxGapFound,
			}
		}
		prev = t
	}
	if end.Sub(prev) > maxGap {
		last := prev
		return ContinuityReport{
			OK: false, Reason: "窗口结束前气象观测中断",
			AnchorAt: &anchor, LastAt: &last, MaxGapFound: maxGapFound,
		}
	}
	last := prev
	return ContinuityReport{OK: true, AnchorAt: &anchor, LastAt: &last, MaxGapFound: maxGapFound}
}

// IsLateObservation 判断一条观测是否为迟到数据。
// 满足任一即迟到：
//  1. 接收时间晚于观测时间超过 lateAfter；
//  2. 线路已存在评估时间不早于 observed_at 的复开结论（由调用方传入 decisionWatermark）。
func IsLateObservation(observedAt, receivedAt time.Time, lateAfter time.Duration, decisionWatermark *time.Time) bool {
	if receivedAt.Sub(observedAt) > lateAfter {
		return true
	}
	if decisionWatermark != nil && !decisionWatermark.Before(observedAt) && receivedAt.After(*decisionWatermark) {
		return true
	}
	return false
}

// ValidateRuleThresholds 校验规则阈值内部一致性：预警阈值必须宽松于停运阈值，载荷上限须在 (0,100]。
func ValidateRuleThresholds(r RuleVersion) error {
	if r.WindWarnMs <= 0 || r.WindStopMs <= 0 || r.WindWarnMs >= r.WindStopMs {
		return apperr.Validation("风速预警阈值必须大于 0 且小于停运阈值")
	}
	if r.VisibilityStopM <= 0 || r.VisibilityWarnM <= r.VisibilityStopM {
		return apperr.Validation("能见度预警阈值必须大于停运阈值")
	}
	if r.SnowfallWarnCm <= 0 || r.SnowfallWarnCm >= r.SnowfallStopCm {
		return apperr.Validation("积雪预警阈值必须大于 0 且小于停运阈值")
	}
	if r.MaxLoadPct <= 0 || r.MaxLoadPct > 100 {
		return apperr.Validation("载荷上限必须位于 (0,100] 区间")
	}
	return nil
}

package domain

import "time"

// Snapshot 为运行窗口创建时刻冻结的环境与设备快照：
// 线路区段拓扑、风雪等级规则版本、载荷规则与全部站点设备状态。
// 窗口存续期间快照不可变，是窗口内运营判定的基准。
type Snapshot struct {
	LineID   string        `json:"line_id"`
	FrozenAt time.Time     `json:"frozen_at"`
	Rule     RuleSnap      `json:"rule"`
	Sections []SectionSnap `json:"sections"`
	Stations       []StationSnap `json:"stations"`
	CurrentStations []Station     `json:"-"`
}

// RuleSnap 为快照中的风雪规则冻结项。
type RuleSnap struct {
	ID              string  `json:"id"`
	VersionNo       int     `json:"version_no"`
	WindWarnMs      float64 `json:"wind_warn_ms"`
	WindStopMs      float64 `json:"wind_stop_ms"`
	VisibilityWarnM float64 `json:"visibility_warn_m"`
	VisibilityStopM float64 `json:"visibility_stop_m"`
	SnowfallWarnCm  float64 `json:"snowfall_warn_cm"`
	SnowfallStopCm  float64 `json:"snowfall_stop_cm"`
	MaxLoadPct      float64 `json:"max_load_pct"`
}

// SectionSnap 为快照中的支架区段冻结项。
type SectionSnap struct {
	ID        string `json:"id"`
	Seq       int    `json:"seq"`
	TowerFrom string `json:"tower_from"`
	TowerTo   string `json:"tower_to"`
	BaseRisk  int    `json:"base_risk"`
	Status    string `json:"status"`
}

// StationSnap 为快照中的站点设备状态冻结项。
type StationSnap struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	DeviceStatus string `json:"device_status"`
}

// FreezeSnapshot 由当前领域对象组装窗口快照。
func FreezeSnapshot(lineID string, now time.Time, rule RuleVersion, sections []Section, stations []Station) Snapshot {
	snap := Snapshot{
		LineID:   lineID,
		FrozenAt: now.UTC(),
		Rule: RuleSnap{
			ID:              rule.ID,
			VersionNo:       rule.VersionNo,
			WindWarnMs:      rule.WindWarnMs,
			WindStopMs:      rule.WindStopMs,
			VisibilityWarnM: rule.VisibilityWarnM,
			VisibilityStopM: rule.VisibilityStopM,
			SnowfallWarnCm:  rule.SnowfallWarnCm,
			SnowfallStopCm:  rule.SnowfallStopCm,
			MaxLoadPct:      rule.MaxLoadPct,
		},
		Sections: make([]SectionSnap, 0, len(sections)),
		Stations: make([]StationSnap, 0, len(stations)),
	}
	for _, s := range sections {
		snap.Sections = append(snap.Sections, SectionSnap{
			ID: s.ID, Seq: s.Seq, TowerFrom: s.TowerFrom, TowerTo: s.TowerTo,
			BaseRisk: s.BaseRisk, Status: string(s.Status),
		})
	}
	for _, st := range stations {
		snap.Stations = append(snap.Stations, StationSnap{
			ID: st.ID, Name: st.Name, Kind: string(st.Kind), DeviceStatus: string(st.DeviceStatus),
		})
	}
	return snap
}

// AllDevicesNormal 判断快照内全部站点设备是否处于正常状态。
func (s Snapshot) AllDevicesNormal() bool {
	if len(s.CurrentStations) > 0 {
		for _, st := range s.CurrentStations {
			if st.DeviceStatus != DeviceNormal {
				return false
			}
		}
		return true
	}
	for _, st := range s.Stations {
		if st.DeviceStatus != string(DeviceNormal) {
			return false
		}
	}
	return true
}

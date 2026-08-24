// Package testutil 提供测试公共装配：真实临时 SQLite 文件、手动时钟与常用种子数据。
// 所有测试均落盘到 t.TempDir() 下的真实数据库文件，绝不使用 :memory:。
package testutil

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"sudao/internal/clock"
	"sudao/internal/config"
	"sudao/internal/domain"
	"sudao/internal/service"
	"sudao/internal/store/sqlite"
)

// Env 聚合测试环境。
type Env struct {
	T      *testing.T
	Clock  *clock.Manual
	Deps   service.Deps
	Svc    *service.Services
	DBPath string
}

// BaseTime 为测试统一基准时间。
var BaseTime = time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)

// NewEnv 创建测试环境：临时目录下的真实 SQLite 文件 + 手动时钟。
func NewEnv(t *testing.T) *Env {
	t.Helper()
	c := clock.NewManual(BaseTime)
	cfg := config.Config{
		Port:             0,
		DBPath:           filepath.Join(t.TempDir(), "test.db"),
		ObsMaxGap:        10 * time.Minute,
		ObsLateAfter:     30 * time.Minute,
		PermitTTL:        24 * time.Hour,
		JobInterval:      time.Second,
		JobRetryBackoff:  time.Minute,
		JobMaxAttempts:   5,
		WindowExpireLead: 30 * time.Minute,
		AlertDedupe:      30 * time.Minute,
		ShutdownGrace:    5 * time.Second,
	}
	db, err := sqlite.Open(context.Background(), cfg.DBPath)
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	deps := service.Deps{DB: db, Clock: c, Cfg: cfg}
	return &Env{
		T: t, Clock: c, Deps: deps,
		Svc:    service.NewServices(deps),
		DBPath: cfg.DBPath,
	}
}

// Ctx 返回背景上下文。
func (e *Env) Ctx() context.Context { return context.Background() }

// Must 断言无错误，失败即终止测试。
func (e *Env) Must(err error) {
	e.T.Helper()
	if err != nil {
		e.T.Fatalf("操作失败: %v", err)
	}
}

// NewLine 创建并激活一条线路（含两个支架区段与两个站点）。
func (e *Env) NewLine(code string) *domain.Line {
	e.T.Helper()
	line, err := e.Svc.Line.CreateLine(e.Ctx(), "tester", service.CreateLineInput{
		Code: code, Name: "测试索道-" + code, Region: "测试山区",
	})
	e.Must(err)
	updated, err := e.Svc.Line.UpdateLineStatus(e.Ctx(), "tester", line.ID, domain.LineActive, line.Version)
	e.Must(err)
	return updated
}

// AddSections 为线路添加 n 个支架区段（风险等级 1..5 循环）。
func (e *Env) AddSections(lineID string, n int) []domain.Section {
	e.T.Helper()
	sections := make([]domain.Section, 0, n)
	for i := 1; i <= n; i++ {
		sec, err := e.Svc.Line.AddSection(e.Ctx(), "tester", lineID, service.AddSectionInput{
			Seq: i, TowerFrom: tower(i), TowerTo: tower(i + 1),
			LengthM: 500, BaseRisk: (i % 5) + 1,
		})
		e.Must(err)
		sections = append(sections, *sec)
	}
	return sections
}

// tower 生成支架编号。
func tower(i int) string {
	return "T" + string(rune('A'+i-1))
}

// AddStations 为线路添加驱动站与迂回站各一座。
func (e *Env) AddStations(lineID string) []domain.Station {
	e.T.Helper()
	drive, err := e.Svc.Line.AddStation(e.Ctx(), "tester", lineID, service.AddStationInput{
		Kind: domain.StationDrive, Name: "下站驱动",
	})
	e.Must(err)
	ret, err := e.Svc.Line.AddStation(e.Ctx(), "tester", lineID, service.AddStationInput{
		Kind: domain.StationReturn, Name: "上站迂回",
	})
	e.Must(err)
	return []domain.Station{*drive, *ret}
}

// EnableRule 创建并启用默认风雪规则（载荷上限 100%）。
func (e *Env) EnableRule(lineID string) *domain.RuleVersion {
	e.T.Helper()
	rule, err := e.Svc.Rule.CreateRule(e.Ctx(), "tester", lineID, service.CreateRuleInput{
		WindWarnMs: 12, WindStopMs: 17,
		VisibilityWarnM: 800, VisibilityStopM: 300,
		SnowfallWarnCm: 10, SnowfallStopCm: 25,
		MaxLoadPct: 100,
	})
	e.Must(err)
	enabled, err := e.Svc.Rule.EnableRule(e.Ctx(), "tester", rule.ID, rule.Version)
	e.Must(err)
	return enabled
}

// RecordObs 在当前时刻记录一条常规观测（风速 5、能见度 2000、积雪 2）。
func (e *Env) RecordObs(lineID string) *domain.Observation {
	e.T.Helper()
	obs, err := e.Svc.Weather.RecordObservation(e.Ctx(), "tester", lineID, service.RecordObservationInput{
		ObservedAt: e.Clock.Now(), WindMs: 5, VisibilityM: 2000, SnowfallCm: 2, TempC: -3,
	})
	e.Must(err)
	return obs
}

// RecordObsAt 在指定时刻记录一条自定义观测。
func (e *Env) RecordObsAt(lineID string, at time.Time, wind, visibility, snow float64) *domain.Observation {
	e.T.Helper()
	obs, err := e.Svc.Weather.RecordObservation(e.Ctx(), "tester", lineID, service.RecordObservationInput{
		ObservedAt: at, WindMs: wind, VisibilityM: visibility, SnowfallCm: snow, TempC: -3,
	})
	e.Must(err)
	return obs
}

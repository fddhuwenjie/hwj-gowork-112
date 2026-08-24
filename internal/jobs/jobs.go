package jobs

import (
	"database/sql"
	"log/slog"

	"sudao/internal/clock"
	"sudao/internal/config"
	"sudao/internal/service"
)

// Workers 聚合各后台作业的实现。
type Workers struct {
	Svc  *service.Services
	Deps service.Deps
	Log  *slog.Logger
}

// NewWorkers 创建作业实现集合。
func NewWorkers(svc *service.Services, deps service.Deps, log *slog.Logger) *Workers {
	return &Workers{Svc: svc, Deps: deps, Log: log}
}

// RegisterAll 将全部周期作业注册到调度器。
// 周期统一为 cfg.JobInterval 的倍数，保持扫描节奏一致。
func (w *Workers) RegisterAll(s *Scheduler) {
	interval := w.Deps.Cfg.JobInterval
	s.Register(KindWeatherScan, w.WeatherScan, interval)
	s.Register(KindMaintenanceTimeout, w.MaintenanceTimeout, interval)
	s.Register(KindWindowExpiry, w.WindowExpiry, interval)
	s.Register(KindPermitExpiry, w.PermitExpiry, interval)
	s.Register(KindRetry, w.RetryFailed, interval)
}

// NewSchedulerWithWorkers 便捷组装：创建调度器、注册全部作业并返回。
func NewSchedulerWithWorkers(db *sql.DB, c clock.Clock, cfg config.Config, log *slog.Logger, svc *service.Services, deps service.Deps) *Scheduler {
	s := NewScheduler(db, c, cfg, log)
	NewWorkers(svc, deps, log).RegisterAll(s)
	return s
}

// Package httpapi 组装 HTTP 服务：路由注册、请求解析与响应输出。
// 处理器保持薄层，全部业务规则位于 service 层。
package httpapi

import (
	"database/sql"
	"log/slog"

	"sudao/internal/clock"
	"sudao/internal/config"
	"sudao/internal/httpx"
	"sudao/internal/jobs"
	"sudao/internal/service"
)

// Server 为 HTTP API 服务器。
type Server struct {
	svc   *service.Services
	deps  service.Deps
	sched *jobs.Scheduler
	db    *sql.DB
	log   *slog.Logger
	cfg   config.Config
	clock clock.Clock
}

// NewServer 创建 HTTP API 服务器。
func NewServer(svc *service.Services, deps service.Deps, sched *jobs.Scheduler, log *slog.Logger) *Server {
	return &Server{
		svc: svc, deps: deps, sched: sched,
		db: deps.DB, log: log, cfg: deps.Cfg, clock: deps.Clock,
	}
}

// Router 构建包含全部路由与中间件的路由器。
func (s *Server) Router() *httpx.Router {
	rt := httpx.NewRouter(
		httpx.RequestID,
		httpx.Recover(s.log),
		httpx.Logging(s.log),
		httpx.Idempotency(s.db, s.clock),
	)
	s.registerAdmin(rt)
	s.registerLineRoutes(rt)
	s.registerRuleWeatherRoutes(rt)
	s.registerWindowRoutes(rt)
	s.registerShutdownRoutes(rt)
	s.registerMaintenanceRoutes(rt)
	s.registerPermitRoutes(rt)
	s.registerQueryRoutes(rt)
	return rt
}

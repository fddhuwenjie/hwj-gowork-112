package httpapi

import (
	"net/http"

	"sudao/internal/httpx"
)

// registerAdmin 注册健康检查等管理端点。
func (s *Server) registerAdmin(rt *httpx.Router) {
	rt.GET("/healthz", s.healthz)
}

// healthz 健康检查：返回 200 并确认数据库可用。
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) error {
	if err := s.db.PingContext(r.Context()); err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"status": "ok"})
	return nil
}

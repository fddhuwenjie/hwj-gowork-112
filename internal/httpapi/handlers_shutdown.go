package httpapi

import (
	"net/http"

	"sudao/internal/httpx"
)

// registerShutdownRoutes 注册停运命令与封锁路由。
func (s *Server) registerShutdownRoutes(rt *httpx.Router) {
	rt.POST("/api/v1/lines/{id}/shutdown-commands", s.issueShutdown)
	rt.GET("/api/v1/lines/{id}/shutdown-commands", s.listShutdownCommands)
	rt.GET("/api/v1/lines/{id}/lockouts", s.listLockouts)
	rt.POST("/api/v1/lockouts/{id}/release", s.releaseLockout)
}

// issueShutdownRequest 为停运命令请求体。
type issueShutdownRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
	Reason         string `json:"reason"`
}

// issueShutdown 下达停运命令（幂等键去重，事务内完成封锁与工单启用）。
func (s *Server) issueShutdown(w http.ResponseWriter, r *http.Request) error {
	var in issueShutdownRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	result, err := s.svc.Shutdown.IssueCommand(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.IdempotencyKey, in.Reason)
	if err != nil {
		return err
	}
	if result.Replayed {
		httpx.OK(w, result)
		return nil
	}
	httpx.Created(w, result)
	return nil
}

// listShutdownCommands 稳定分页列出停运命令。
func (s *Server) listShutdownCommands(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Shutdown.ListCommands(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// listLockouts 稳定分页列出封锁。
func (s *Server) listLockouts(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Shutdown.ListLockouts(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// releaseLockout 解除停运封锁。
func (s *Server) releaseLockout(w http.ResponseWriter, r *http.Request) error {
	lockout, err := s.svc.Shutdown.ReleaseLockout(r.Context(), httpx.Actor(r), httpx.Param(r, "id"))
	if err != nil {
		return err
	}
	httpx.OK(w, lockout)
	return nil
}

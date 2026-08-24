package httpapi

import (
	"net/http"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/httpx"
)

// registerWindowRoutes 注册运行窗口路由。
func (s *Server) registerWindowRoutes(rt *httpx.Router) {
	rt.POST("/api/v1/lines/{id}/windows", s.planWindow)
	rt.GET("/api/v1/lines/{id}/windows", s.listWindows)
	rt.GET("/api/v1/windows/{id}", s.getWindow)
	rt.POST("/api/v1/windows/{id}/open", s.openWindow)
	rt.POST("/api/v1/windows/{id}/close", s.closeWindow)
}

// planWindowRequest 为运营计划请求体。
type planWindowRequest struct {
	PlannedStart time.Time `json:"planned_start"`
	PlannedEnd   time.Time `json:"planned_end"`
}

// planWindow 制定运营计划并冻结快照。
func (s *Server) planWindow(w http.ResponseWriter, r *http.Request) error {
	var in planWindowRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	win, err := s.svc.Window.PlanWindow(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.PlannedStart, in.PlannedEnd)
	if err != nil {
		return err
	}
	httpx.Created(w, win)
	return nil
}

// listWindows 稳定分页列出线路窗口。
func (s *Server) listWindows(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Window.ListWindows(r.Context(), httpx.Param(r, "id"), cursor, limit, httpx.QueryString(r, "status"))
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// getWindow 查询窗口详情（含冻结快照）。
func (s *Server) getWindow(w http.ResponseWriter, r *http.Request) error {
	win, err := s.svc.Window.GetWindow(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		return err
	}
	httpx.OK(w, win)
	return nil
}

// windowActionRequest 为开窗/关窗请求体。
type windowActionRequest struct {
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

// openWindow 开窗运营。
func (s *Server) openWindow(w http.ResponseWriter, r *http.Request) error {
	var in windowActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Version <= 0 {
		return apperr.Validation("必须携带当前版本号 version")
	}
	win, err := s.svc.Window.OpenWindow(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, win)
	return nil
}

// closeWindow 关窗（连续性校验决定正常/异常关闭）。
func (s *Server) closeWindow(w http.ResponseWriter, r *http.Request) error {
	var in windowActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Version <= 0 {
		return apperr.Validation("必须携带当前版本号 version")
	}
	win, err := s.svc.Window.CloseWindow(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version, in.Reason)
	if err != nil {
		return err
	}
	httpx.OK(w, win)
	return nil
}

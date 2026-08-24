package httpapi

import (
	"net/http"

	"sudao/internal/httpx"
)

// registerPermitRoutes 注册复开许可路由。
func (s *Server) registerPermitRoutes(rt *httpx.Router) {
	rt.GET("/api/v1/lines/{id}/permits", s.listPermits)
	rt.GET("/api/v1/permits/{id}", s.getPermit)
	rt.POST("/api/v1/permits/{id}/review", s.reviewPermit)
	rt.POST("/api/v1/permits/{id}/issue", s.issuePermit)
	rt.POST("/api/v1/permits/{id}/reject", s.rejectPermit)
}

// listPermits 稳定分页列出线路许可。
func (s *Server) listPermits(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Permit.ListPermits(r.Context(), httpx.Param(r, "id"), cursor, limit, httpx.QueryString(r, "status"))
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// getPermit 查询许可详情（含条件快照）。
func (s *Server) getPermit(w http.ResponseWriter, r *http.Request) error {
	permit, err := s.svc.Permit.GetPermit(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		return err
	}
	httpx.OK(w, permit)
	return nil
}

// permitActionRequest 为许可操作请求体。
type permitActionRequest struct {
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

// reviewPermit 复开复核：重新评估条件并固化快照。
func (s *Server) reviewPermit(w http.ResponseWriter, r *http.Request) error {
	var in permitActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	permit, err := s.svc.Permit.ReviewPermit(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, permit)
	return nil
}

// issuePermit 签发运营许可。
func (s *Server) issuePermit(w http.ResponseWriter, r *http.Request) error {
	var in permitActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	permit, err := s.svc.Permit.IssuePermit(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, permit)
	return nil
}

// rejectPermit 驳回待复核许可。
func (s *Server) rejectPermit(w http.ResponseWriter, r *http.Request) error {
	var in permitActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	permit, err := s.svc.Permit.RejectPermit(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version, in.Reason)
	if err != nil {
		return err
	}
	httpx.OK(w, permit)
	return nil
}

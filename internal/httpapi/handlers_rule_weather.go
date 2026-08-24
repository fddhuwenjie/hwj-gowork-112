package httpapi

import (
	"net/http"

	"sudao/internal/httpx"
	"sudao/internal/service"
)

// registerRuleWeatherRoutes 注册风雪规则与气象观测路由。
func (s *Server) registerRuleWeatherRoutes(rt *httpx.Router) {
	rt.POST("/api/v1/lines/{id}/rules", s.createRule)
	rt.GET("/api/v1/lines/{id}/rules", s.listRules)
	rt.POST("/api/v1/rules/{id}/enable", s.enableRule)
	rt.POST("/api/v1/lines/{id}/observations", s.recordObservation)
	rt.GET("/api/v1/lines/{id}/observations", s.listObservations)
}

// createRule 创建风雪规则版本。
func (s *Server) createRule(w http.ResponseWriter, r *http.Request) error {
	var in service.CreateRuleInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	rule, err := s.svc.Rule.CreateRule(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.Created(w, rule)
	return nil
}

// listRules 稳定分页列出规则版本。
func (s *Server) listRules(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Rule.ListRules(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// enableRuleRequest 为规则启用请求体。
type enableRuleRequest struct {
	Version int `json:"version"`
}

// enableRule 启用规则版本（事务内停用其它版本，乐观锁）。
func (s *Server) enableRule(w http.ResponseWriter, r *http.Request) error {
	var in enableRuleRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	rule, err := s.svc.Rule.EnableRule(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, rule)
	return nil
}

// recordObservation 上报气象观测。
func (s *Server) recordObservation(w http.ResponseWriter, r *http.Request) error {
	var in service.RecordObservationInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	obs, err := s.svc.Weather.RecordObservation(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.Created(w, obs)
	return nil
}

// listObservations 稳定分页列出观测。
func (s *Server) listObservations(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Weather.ListObservations(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

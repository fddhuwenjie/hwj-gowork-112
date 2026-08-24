package httpapi

import (
	"net/http"

	"sudao/internal/domain"
	"sudao/internal/httpx"
	"sudao/internal/service"
)

// registerLineRoutes 注册线路、支架区段与驱动站路由。
func (s *Server) registerLineRoutes(rt *httpx.Router) {
	rt.POST("/api/v1/lines", s.createLine)
	rt.GET("/api/v1/lines", s.listLines)
	rt.GET("/api/v1/lines/{id}", s.getLine)
	rt.PATCH("/api/v1/lines/{id}", s.updateLine)
	rt.POST("/api/v1/lines/{id}/sections", s.addSection)
	rt.GET("/api/v1/lines/{id}/sections", s.listSections)
	rt.PATCH("/api/v1/sections/{id}", s.updateSection)
	rt.POST("/api/v1/lines/{id}/stations", s.addStation)
	rt.GET("/api/v1/lines/{id}/stations", s.listStations)
	rt.PATCH("/api/v1/stations/{id}", s.updateStation)
}

// createLine 线路建档。
func (s *Server) createLine(w http.ResponseWriter, r *http.Request) error {
	var in service.CreateLineInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	line, err := s.svc.Line.CreateLine(r.Context(), httpx.Actor(r), in)
	if err != nil {
		return err
	}
	httpx.Created(w, line)
	return nil
}

// listLines 稳定分页列出线路。
func (s *Server) listLines(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Line.ListLines(r.Context(), cursor, limit, httpx.QueryString(r, "status"))
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// getLine 查询线路详情。
func (s *Server) getLine(w http.ResponseWriter, r *http.Request) error {
	line, err := s.svc.Line.GetLine(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		return err
	}
	httpx.OK(w, line)
	return nil
}

// updateLineRequest 为线路状态修改请求体。
type updateLineRequest struct {
	Status  domain.LineStatus `json:"status"`
	Version int               `json:"version"`
}

// updateLine 线路状态变更（乐观锁）。
func (s *Server) updateLine(w http.ResponseWriter, r *http.Request) error {
	var in updateLineRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	line, err := s.svc.Line.UpdateLineStatus(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Status, in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, line)
	return nil
}

// addSection 追加支架区段。
func (s *Server) addSection(w http.ResponseWriter, r *http.Request) error {
	var in service.AddSectionInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	sec, err := s.svc.Line.AddSection(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.Created(w, sec)
	return nil
}

// listSections 稳定分页列出线路区段。
func (s *Server) listSections(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Line.ListSections(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// updateSection 修改区段（乐观锁）。
func (s *Server) updateSection(w http.ResponseWriter, r *http.Request) error {
	var in service.UpdateSectionInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	sec, err := s.svc.Line.UpdateSection(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.OK(w, sec)
	return nil
}

// addStation 登记驱动站。
func (s *Server) addStation(w http.ResponseWriter, r *http.Request) error {
	var in service.AddStationInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	st, err := s.svc.Line.AddStation(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.Created(w, st)
	return nil
}

// listStations 稳定分页列出线路站点。
func (s *Server) listStations(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Line.ListStations(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// updateStationRequest 为站点设备状态修改请求体。
type updateStationRequest struct {
	DeviceStatus domain.DeviceStatus `json:"device_status"`
	Version      int                 `json:"version"`
}

// updateStation 修改站点设备状态（乐观锁）。
func (s *Server) updateStation(w http.ResponseWriter, r *http.Request) error {
	var in updateStationRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	st, err := s.svc.Line.UpdateStationDevice(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.DeviceStatus, in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, st)
	return nil
}

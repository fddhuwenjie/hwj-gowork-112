package httpapi

import (
	"net/http"

	"sudao/internal/apperr"
	"sudao/internal/httpx"
	"sudao/internal/repo"
)

// registerQueryRoutes 注册分析查询、预警、审计与后台作业路由。
func (s *Server) registerQueryRoutes(rt *httpx.Router) {
	rt.GET("/api/v1/queries/worsening-lines", s.worseningLines)
	rt.GET("/api/v1/queries/section-risk", s.sectionRisk)
	rt.GET("/api/v1/queries/crew-conflicts", s.crewConflicts)
	rt.GET("/api/v1/queries/reopen-gaps", s.reopenGaps)
	rt.GET("/api/v1/lines/{id}/alerts", s.listAlerts)
	rt.GET("/api/v1/audit", s.listAudit)
	rt.GET("/api/v1/jobs", s.listJobs)
	rt.POST("/api/v1/jobs/{id}/retry", s.retryJob)
}

// worseningLines 风雪连续恶化线路查询。
func (s *Server) worseningLines(w http.ResponseWriter, r *http.Request) error {
	hours, err := httpx.QueryInt(r, "hours", 3)
	if err != nil {
		return err
	}
	minPoints, err := httpx.QueryInt(r, "min_points", 3)
	if err != nil {
		return err
	}
	items, err := s.svc.Query.WorseningLines(r.Context(), hours, minPoints)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"items": items})
	return nil
}

// sectionRisk 支架风险排序查询。
func (s *Server) sectionRisk(w http.ResponseWriter, r *http.Request) error {
	lineID := httpx.QueryString(r, "line_id")
	if lineID == "" {
		return apperr.Validation("查询参数 line_id 不能为空")
	}
	items, err := s.svc.Query.SectionRisk(r.Context(), lineID)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"items": items})
	return nil
}

// crewConflicts 检修资源冲突查询。
func (s *Server) crewConflicts(w http.ResponseWriter, r *http.Request) error {
	items, err := s.svc.Query.CrewConflicts(r.Context())
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"items": items})
	return nil
}

// reopenGaps 复开条件缺口查询。
func (s *Server) reopenGaps(w http.ResponseWriter, r *http.Request) error {
	items, err := s.svc.Query.ReopenGaps(r.Context(), httpx.QueryString(r, "line_id"))
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"items": items})
	return nil
}

// listAlerts 稳定分页列出线路预警。
func (s *Server) listAlerts(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := repo.Alerts.ListPage(r.Context(), s.db, httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return apperr.Internal(err)
	}
	httpx.OK(w, page)
	return nil
}

// listAudit 稳定分页查询审计事件。
func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := repo.Audits.List(r.Context(), s.db,
		httpx.QueryString(r, "entity"), httpx.QueryString(r, "entity_id"), cursor, limit)
	if err != nil {
		return apperr.Internal(err)
	}
	httpx.OK(w, page)
	return nil
}

// listJobs 稳定分页列出后台作业执行记录。
func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := repo.Jobs.ListPage(r.Context(), s.db, cursor, limit, httpx.QueryString(r, "status"))
	if err != nil {
		return apperr.Internal(err)
	}
	httpx.OK(w, page)
	return nil
}

// retryJob 手工重试失败作业。
func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) error {
	ok, err := s.sched.Requeue(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		return apperr.Internal(err)
	}
	if !ok {
		return apperr.StateConflict("仅失败状态的作业可以重试")
	}
	job, err := repo.Jobs.Get(r.Context(), s.db, httpx.Param(r, "id"))
	if err != nil {
		return apperr.Internal(err)
	}
	httpx.OK(w, job)
	return nil
}

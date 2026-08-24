package httpapi

import (
	"net/http"

	"sudao/internal/apperr"
	"sudao/internal/domain"
	"sudao/internal/httpx"
	"sudao/internal/service"
)

// registerMaintenanceRoutes 注册检修工单、钢索巡检、载荷试验与救援预案路由。
func (s *Server) registerMaintenanceRoutes(rt *httpx.Router) {
	rt.POST("/api/v1/lines/{id}/work-orders", s.createWorkOrder)
	rt.GET("/api/v1/lines/{id}/work-orders", s.listWorkOrders)
	rt.GET("/api/v1/work-orders/{id}", s.getWorkOrder)
	rt.POST("/api/v1/work-orders/{id}/start", s.startWorkOrder)
	rt.POST("/api/v1/work-orders/{id}/finish", s.finishWorkOrder)
	rt.POST("/api/v1/lines/{id}/inspection-rounds", s.createRound)
	rt.GET("/api/v1/lines/{id}/inspection-rounds", s.listRounds)
	rt.GET("/api/v1/rounds/{id}", s.getRound)
	rt.POST("/api/v1/rounds/{id}/entries", s.addEntry)
	rt.POST("/api/v1/rounds/{id}/seal", s.sealRound)
	rt.POST("/api/v1/lines/{id}/load-tests", s.recordLoadTest)
	rt.GET("/api/v1/lines/{id}/load-tests", s.listLoadTests)
	rt.POST("/api/v1/lines/{id}/rescue-plans", s.createRescuePlan)
	rt.GET("/api/v1/lines/{id}/rescue-plans", s.listRescuePlans)
	rt.POST("/api/v1/rescue-plans/{id}/activate", s.activateRescuePlan)
	rt.POST("/api/v1/rescue-plans/{id}/confirmations", s.confirmRescuePlan)
	rt.GET("/api/v1/lines/{id}/rescue-confirmations", s.listConfirmations)
}

// createWorkOrder 创建检修工单（校验与运营窗口不冲突）。
func (s *Server) createWorkOrder(w http.ResponseWriter, r *http.Request) error {
	var in service.CreateWorkOrderInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	order, err := s.svc.WorkOrder.CreateWorkOrder(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.Created(w, order)
	return nil
}

// listWorkOrders 稳定分页列出工单。
func (s *Server) listWorkOrders(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.WorkOrder.ListWorkOrders(r.Context(), httpx.Param(r, "id"), cursor, limit, httpx.QueryString(r, "status"))
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// getWorkOrder 查询工单详情。
func (s *Server) getWorkOrder(w http.ResponseWriter, r *http.Request) error {
	order, err := s.svc.WorkOrder.GetWorkOrder(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		return err
	}
	httpx.OK(w, order)
	return nil
}

// orderActionRequest 为工单状态推进请求体。
type orderActionRequest struct {
	Version int `json:"version"`
}

// startWorkOrder 工单开工。
func (s *Server) startWorkOrder(w http.ResponseWriter, r *http.Request) error {
	var in orderActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	order, err := s.svc.WorkOrder.StartWorkOrder(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, order)
	return nil
}

// finishWorkOrder 工单完工。
func (s *Server) finishWorkOrder(w http.ResponseWriter, r *http.Request) error {
	var in orderActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	order, err := s.svc.WorkOrder.FinishWorkOrder(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, order)
	return nil
}

// createRoundRequest 为巡检轮次请求体。
type createRoundRequest struct {
	Kind          domain.RoundKind `json:"kind"`
	LinkedRoundID string           `json:"linked_round_id"`
}

// createRound 建立巡检轮次（异常关闭后只允许关联复检）。
func (s *Server) createRound(w http.ResponseWriter, r *http.Request) error {
	var in createRoundRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	round, err := s.svc.Inspection.CreateRound(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Kind, in.LinkedRoundID)
	if err != nil {
		return err
	}
	httpx.Created(w, round)
	return nil
}

// listRounds 稳定分页列出巡检轮次。
func (s *Server) listRounds(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Inspection.ListRounds(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// getRound 查询轮次及全部巡检记录。
func (s *Server) getRound(w http.ResponseWriter, r *http.Request) error {
	round, entries, err := s.svc.Inspection.GetRound(r.Context(), httpx.Param(r, "id"))
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"round": round, "entries": entries})
	return nil
}

// addEntryRequest 为巡检记录请求体。
type addEntryRequest struct {
	SectionID string             `json:"section_id"`
	Result    domain.EntryResult `json:"result"`
	Note      string             `json:"note"`
}

// addEntry 录入分区巡检记录。
func (s *Server) addEntry(w http.ResponseWriter, r *http.Request) error {
	var in addEntryRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	entry, err := s.svc.Inspection.AddEntry(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.SectionID, in.Result, in.Note)
	if err != nil {
		return err
	}
	httpx.Created(w, entry)
	return nil
}

// sealRound 封存巡检轮次（事务：封存 + 异常生成）。
func (s *Server) sealRound(w http.ResponseWriter, r *http.Request) error {
	var in orderActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Version <= 0 {
		return apperr.Validation("必须携带当前版本号 version")
	}
	result, err := s.svc.Inspection.SealRound(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, result)
	return nil
}

// recordLoadTest 登记载荷试验（事务：试验 + 复开许可生成）。
func (s *Server) recordLoadTest(w http.ResponseWriter, r *http.Request) error {
	var in service.RecordLoadTestInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	result, err := s.svc.LoadTest.RecordLoadTest(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in)
	if err != nil {
		return err
	}
	httpx.Created(w, result)
	return nil
}

// listLoadTests 稳定分页列出载荷试验。
func (s *Server) listLoadTests(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.LoadTest.ListLoadTests(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// createPlanRequest 为救援预案请求体。
type createPlanRequest struct {
	Name      string   `json:"name"`
	Resources []string `json:"resources"`
}

// createRescuePlan 创建救援预案。
func (s *Server) createRescuePlan(w http.ResponseWriter, r *http.Request) error {
	var in createPlanRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	plan, err := s.svc.Rescue.CreatePlan(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Name, in.Resources)
	if err != nil {
		return err
	}
	httpx.Created(w, plan)
	return nil
}

// listRescuePlans 稳定分页列出救援预案。
func (s *Server) listRescuePlans(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Rescue.ListPlans(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

// activateRescuePlan 生效救援预案（乐观锁）。
func (s *Server) activateRescuePlan(w http.ResponseWriter, r *http.Request) error {
	var in orderActionRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	plan, err := s.svc.Rescue.ActivatePlan(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.Version)
	if err != nil {
		return err
	}
	httpx.OK(w, plan)
	return nil
}

// confirmPlanRequest 为救援资源确认请求体。
type confirmPlanRequest struct {
	ConfirmedBy string `json:"confirmed_by"`
	Note        string `json:"note"`
}

// confirmRescuePlan 救援资源确认。
func (s *Server) confirmRescuePlan(w http.ResponseWriter, r *http.Request) error {
	var in confirmPlanRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	conf, err := s.svc.Rescue.ConfirmPlan(r.Context(), httpx.Actor(r), httpx.Param(r, "id"), in.ConfirmedBy, in.Note)
	if err != nil {
		return err
	}
	httpx.Created(w, conf)
	return nil
}

// listConfirmations 稳定分页列出救援确认记录。
func (s *Server) listConfirmations(w http.ResponseWriter, r *http.Request) error {
	cursor, limit, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	page, err := s.svc.Rescue.ListConfirmations(r.Context(), httpx.Param(r, "id"), cursor, limit)
	if err != nil {
		return err
	}
	httpx.OK(w, page)
	return nil
}

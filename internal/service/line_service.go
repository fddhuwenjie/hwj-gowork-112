package service

import (
	"context"
	"strings"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
)

// LineService 负责线路建档、支架拓扑与驱动站设备管理。
type LineService struct {
	deps Deps
}

// CreateLineInput 为线路建档入参。
type CreateLineInput struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Region string `json:"region"`
}

// CreateLine 线路建档，初始状态为草稿。
func (s *LineService) CreateLine(ctx context.Context, actor string, in CreateLineInput) (*domain.Line, error) {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Region = strings.TrimSpace(in.Region)
	if in.Code == "" || in.Name == "" || in.Region == "" {
		return nil, apperr.Validation("线路代码、名称与所在山区均不能为空")
	}
	now := s.deps.Clock.Now()
	line := domain.Line{
		ID: domain.NewID("ln", now), Code: in.Code, Name: in.Name, Region: in.Region,
		Status: domain.LineDraft, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Lines.Insert(ctx, s.deps.DB, line); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, apperr.StateConflictf("线路代码 %s 已存在", in.Code)
		}
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "line", line.ID, "create", line); err != nil {
		return nil, apperr.Internal(err)
	}
	return &line, nil
}

// GetLine 查询线路详情。
func (s *LineService) GetLine(ctx context.Context, id string) (*domain.Line, error) {
	line, err := mustLine(ctx, s.deps.DB, id)
	if err != nil {
		return nil, err
	}
	return &line, nil
}

// ListLines 稳定分页查询线路。
func (s *LineService) ListLines(ctx context.Context, cursor string, limit int, status string) (repo.Page[domain.Line], error) {
	if status != "" && status != string(domain.LineDraft) &&
		status != string(domain.LineActive) && status != string(domain.LineSuspended) {
		return repo.Page[domain.Line]{}, apperr.Validationf("非法线路状态过滤值: %s", status)
	}
	page, err := repo.Lines.List(ctx, s.deps.DB, cursor, limit, status)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// UpdateLineStatus 线路状态变更（草稿→运营、运营↔暂停），使用乐观锁。
func (s *LineService) UpdateLineStatus(ctx context.Context, actor, id string, to domain.LineStatus, version int) (*domain.Line, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	line, err := mustLine(ctx, s.deps.DB, id)
	if err != nil {
		return nil, err
	}
	if err := domain.CheckLineTransition(id, line.Status, to); err != nil {
		return nil, err
	}
	now := s.deps.Clock.Now()
	n, err := repo.Lines.UpdateStatus(ctx, s.deps.DB, id, to, version, now)
	if err := affectedOrVersionConflict("线路", id, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "line", id, "status:"+string(to), map[string]any{"from": line.Status, "to": to}); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := mustLine(ctx, s.deps.DB, id)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// AddSectionInput 为支架区段入参。
type AddSectionInput struct {
	Seq       int     `json:"seq"`
	TowerFrom string  `json:"tower_from"`
	TowerTo   string  `json:"tower_to"`
	LengthM   float64 `json:"length_m"`
	BaseRisk  int     `json:"base_risk"`
}

// AddSection 为线路追加支架区段，(线路, 序号) 唯一。
func (s *LineService) AddSection(ctx context.Context, actor, lineID string, in AddSectionInput) (*domain.Section, error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return nil, err
	}
	if in.Seq <= 0 {
		return nil, apperr.Validation("区段序号必须为正整数")
	}
	if strings.TrimSpace(in.TowerFrom) == "" || strings.TrimSpace(in.TowerTo) == "" || in.TowerFrom == in.TowerTo {
		return nil, apperr.Validation("起止支架不能为空且不能相同")
	}
	if in.LengthM <= 0 {
		return nil, apperr.Validation("区段长度必须大于 0")
	}
	if in.BaseRisk < 1 || in.BaseRisk > 5 {
		return nil, apperr.Validation("基础风险等级必须位于 1..5")
	}
	now := s.deps.Clock.Now()
	sec := domain.Section{
		ID: domain.NewID("sec", now), LineID: lineID, Seq: in.Seq,
		TowerFrom: in.TowerFrom, TowerTo: in.TowerTo, LengthM: in.LengthM,
		BaseRisk: in.BaseRisk, Status: domain.SectionNormal, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Sections.Insert(ctx, s.deps.DB, sec); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, apperr.StateConflictf("线路区段序号 %d 已存在", in.Seq)
		}
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "section", sec.ID, "create", sec); err != nil {
		return nil, apperr.Internal(err)
	}
	return &sec, nil
}

// ListSections 稳定分页查询线路区段。
func (s *LineService) ListSections(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.Section], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.Section]{}, err
	}
	page, err := repo.Sections.ListPage(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// UpdateSectionInput 为区段修改入参。
type UpdateSectionInput struct {
	BaseRisk *int                 `json:"base_risk"`
	Status   domain.SectionStatus `json:"status"`
	Version  int                  `json:"version"`
}

// UpdateSection 修改区段风险等级或状态，使用乐观锁。
func (s *LineService) UpdateSection(ctx context.Context, actor, id string, in UpdateSectionInput) (*domain.Section, error) {
	if in.Version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	sec, err := repo.Sections.Get(ctx, s.deps.DB, id)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("区段 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	if in.BaseRisk != nil {
		if *in.BaseRisk < 1 || *in.BaseRisk > 5 {
			return nil, apperr.Validation("基础风险等级必须位于 1..5")
		}
		sec.BaseRisk = *in.BaseRisk
	}
	if in.Status != "" {
		switch in.Status {
		case domain.SectionNormal, domain.SectionIsolated, domain.SectionDecommission:
			sec.Status = in.Status
		default:
			return nil, apperr.Validationf("非法区段状态: %s", in.Status)
		}
	}
	sec.UpdatedAt = s.deps.Clock.Now()
	n, err := repo.Sections.Update(ctx, s.deps.DB, sec)
	if err := affectedOrVersionConflict("区段", id, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "section", id, "update", in); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Sections.Get(ctx, s.deps.DB, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// AddStationInput 为驱动站入参。
type AddStationInput struct {
	Kind domain.StationKind `json:"kind"`
	Name string             `json:"name"`
}

// AddStation 为线路登记驱动站/迂回站，设备初始状态为正常。
func (s *LineService) AddStation(ctx context.Context, actor, lineID string, in AddStationInput) (*domain.Station, error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return nil, err
	}
	if in.Kind != domain.StationDrive && in.Kind != domain.StationReturn {
		return nil, apperr.Validation("站点类型必须为 drive 或 return")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, apperr.Validation("站点名称不能为空")
	}
	now := s.deps.Clock.Now()
	st := domain.Station{
		ID: domain.NewID("st", now), LineID: lineID, Kind: in.Kind, Name: in.Name,
		DeviceStatus: domain.DeviceNormal, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.Stations.Insert(ctx, s.deps.DB, st); err != nil {
		return nil, apperr.Internal(err)
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "station", st.ID, "create", st); err != nil {
		return nil, apperr.Internal(err)
	}
	return &st, nil
}

// ListStations 稳定分页查询线路站点。
func (s *LineService) ListStations(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.Station], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.Station]{}, err
	}
	page, err := repo.Stations.ListPage(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// UpdateStationDevice 修改站点设备状态，使用乐观锁。
func (s *LineService) UpdateStationDevice(ctx context.Context, actor, id string, status domain.DeviceStatus, version int) (*domain.Station, error) {
	if version <= 0 {
		return nil, apperr.Validation("必须携带当前版本号 version 以进行乐观锁校验")
	}
	switch status {
	case domain.DeviceNormal, domain.DeviceFault, domain.DeviceMaintenance:
	default:
		return nil, apperr.Validationf("非法设备状态: %s", status)
	}
	// 先确认站点存在，避免用陈旧版本号写入不存在的 id 时被误报为
	// VERSION_CONFLICT（应为 NOT_FOUND）。乐观锁令牌来自调用方携带的 version，
	// 不从这次预读取值——否则会丢弃客户端版本号，使陈旧写入不再冲突。
	// 先确认站点存在，避免用陈旧版本号写入不存在的 id 时被误报为
	// VERSION_CONFLICT（应为 NOT_FOUND）。乐观锁令牌来自调用方携带的 version，
	// 不从这次预读取值——否则会丢弃客户端版本号，使陈旧写入不再冲突。
	if _, err := repo.Stations.Get(ctx, s.deps.DB, id); err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("站点 %s 不存在", id)
		}
		return nil, apperr.Internal(err)
	}
	now := s.deps.Clock.Now()
	n, err := repo.Stations.UpdateDeviceStatus(ctx, s.deps.DB, id, status, version, now)
	if err := affectedOrVersionConflict("站点", id, n, err); err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "station", id, "device:"+string(status), nil); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Stations.Get(ctx, s.deps.DB, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

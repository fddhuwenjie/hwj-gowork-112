// Package service 实现全部业务用例。服务层编排领域规则、仓储与真实事务，
// 不感知 HTTP 细节；所有写操作通过 audit 在与业务相同的事务内留痕。
package service

import (
	"context"
	"database/sql"

	"sudao/internal/apperr"
	"sudao/internal/clock"
	"sudao/internal/config"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// Deps 为全部服务共享的依赖。
type Deps struct {
	DB    *sql.DB
	Clock clock.Clock
	Cfg   config.Config
}

// Services 聚合所有业务服务，便于 HTTP 层与后台作业注入。
type Services struct {
	Line       *LineService
	Rule       *RuleService
	Weather    *WeatherService
	Window     *WindowService
	Shutdown   *ShutdownService
	WorkOrder  *WorkOrderService
	Inspection *InspectionService
	LoadTest   *LoadTestService
	Rescue     *RescueService
	Permit     *PermitService
	Query      *QueryService
}

// NewServices 组装全部服务。
func NewServices(d Deps) *Services {
	permit := &PermitService{deps: d}
	return &Services{
		Line:       &LineService{deps: d},
		Rule:       &RuleService{deps: d},
		Weather:    &WeatherService{deps: d},
		Window:     &WindowService{deps: d, permit: permit},
		Shutdown:   &ShutdownService{deps: d},
		WorkOrder:  &WorkOrderService{deps: d},
		Inspection: &InspectionService{deps: d},
		LoadTest:   &LoadTestService{deps: d, permit: permit},
		Rescue:     &RescueService{deps: d},
		Permit:     permit,
		Query:      &QueryService{deps: d, permit: permit},
	}
}

// mustLine 在事务或普通连接上读取线路，不存在时返回 NotFound。
func mustLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.Line, error) {
	line, err := repo.Lines.Get(ctx, q, lineID)
	if err != nil {
		if repo.IsNoRows(err) {
			return line, apperr.NotFoundf("线路 %s 不存在", lineID)
		}
		return line, apperr.Internal(err)
	}
	return line, nil
}

// affectedOrVersionConflict 将乐观锁更新结果转换为错误。
func affectedOrVersionConflict(entity, id string, n int64, err error) error {
	if err != nil {
		return apperr.Internal(err)
	}
	if n == 0 {
		return apperr.VersionConflict(entity, id)
	}
	return nil
}

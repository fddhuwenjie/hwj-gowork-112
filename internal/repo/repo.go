// Package repo 提供所有实体的 SQLite 仓储实现。
// 方法第一个参数为 sqlite.Querier，因此同一代码既可在普通连接上执行，
// 也可在真实事务（*sql.Tx）中执行并在失败时整体回滚。
package repo

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// timeLayout 为数据库内时间的统一存储格式（UTC、RFC3339Nano 文本）。
const timeLayout = time.RFC3339Nano

// fmtTime 将时间序列化为存储格式。
func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// FmtTime 将时间序列化为存储格式（供服务层在事务中使用）。
func FmtTime(t time.Time) string { return fmtTime(t) }

// parseTime 解析存储格式时间。
func parseTime(s string) (time.Time, error) {
	return time.Parse(timeLayout, s)
}

// fmtTimePtr 序列化可空时间。
func fmtTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

// scanTimePtr 将可空文本列解析为 *time.Time。
func scanTimePtr(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := parseTime(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// mustJSON 将任意值编码为 JSON 文本；输入均为受控结构，失败时退回空对象。
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Page 为一页稳定分页结果。
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
}

// trimPage 按 limit+1 查询结果裁出一页并计算下一游标（游标为最后一条的 id）。
func trimPage[T any](items []T, limit int, idOf func(T) string) Page[T] {
	page := Page[T]{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextCursor = idOf(items[limit-1])
	}
	return page
}

// boolToInt 将布尔转为 SQLite 整型。
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// IsNoRows 判断是否为 sql.ErrNoRows。
func IsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// 各实体仓储的无状态单例，供服务层与后台作业直接使用。
var (
	Lines        = LineRepo{}
	Sections     = SectionRepo{}
	Stations     = StationRepo{}
	Rules        = RuleRepo{}
	Observations = ObservationRepo{}
	Windows      = WindowRepo{}
	Shutdowns    = ShutdownRepo{}
	WorkOrders   = WorkOrderRepo{}
	Inspections  = InspectionRepo{}
	LoadTests    = LoadTestRepo{}
	Rescues      = RescueRepo{}
	Permits      = PermitRepo{}
	Alerts       = AlertRepo{}
	Audits       = AuditRepo{}
	Jobs         = JobRepo{}
	Idems        = IdemRepo{}
	Queries      = QueryRepo{}
)

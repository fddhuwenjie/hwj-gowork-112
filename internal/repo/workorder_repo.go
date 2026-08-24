package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// WorkOrderRepo 为检修工单仓储。
type WorkOrderRepo struct{}

const orderColumns = `id, line_id, lockout_id, title, section_ids, crew, status,
	deadline_at, started_at, finished_at, version, created_at, updated_at`

// scanOrder 扫描一行工单记录。
func scanOrder(row interface{ Scan(...any) error }) (domain.WorkOrder, error) {
	var o domain.WorkOrder
	var sectionIDs, deadline, created, updated string
	var startedAt, finishedAt sql.NullString
	err := row.Scan(&o.ID, &o.LineID, &o.LockoutID, &o.Title, &sectionIDs, &o.Crew,
		&o.Status, &deadline, &startedAt, &finishedAt, &o.Version, &created, &updated)
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal([]byte(sectionIDs), &o.SectionIDs); err != nil {
		return o, err
	}
	if o.DeadlineAt, err = parseTime(deadline); err != nil {
		return o, err
	}
	if o.StartedAt, err = scanTimePtr(startedAt); err != nil {
		return o, err
	}
	if o.FinishedAt, err = scanTimePtr(finishedAt); err != nil {
		return o, err
	}
	if o.CreatedAt, err = parseTime(created); err != nil {
		return o, err
	}
	o.UpdatedAt, err = parseTime(updated)
	return o, err
}

// Insert 插入新工单。
func (WorkOrderRepo) Insert(ctx context.Context, q sqlite.Querier, o domain.WorkOrder) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO work_orders(`+orderColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		o.ID, o.LineID, o.LockoutID, o.Title, mustJSON(o.SectionIDs), o.Crew, string(o.Status),
		fmtTime(o.DeadlineAt), fmtTimePtr(o.StartedAt), fmtTimePtr(o.FinishedAt),
		o.Version, fmtTime(o.CreatedAt), fmtTime(o.UpdatedAt))
	return err
}

// Get 按 id 查询工单。
func (WorkOrderRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.WorkOrder, error) {
	return scanOrder(q.QueryRowContext(ctx,
		`SELECT `+orderColumns+` FROM work_orders WHERE id=?`, id))
}

// Update 以乐观锁更新工单状态及时间戳，返回受影响行数。
func (WorkOrderRepo) Update(ctx context.Context, q sqlite.Querier, o domain.WorkOrder, expectVersion int) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE work_orders SET status=?, started_at=?, finished_at=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		string(o.Status), fmtTimePtr(o.StartedAt), fmtTimePtr(o.FinishedAt),
		fmtTime(o.UpdatedAt), o.ID, expectVersion)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// OpenOrdersForLine 列出线路全部活动状态工单（复开条件与冲突检测使用）。
func (WorkOrderRepo) OpenOrdersForLine(ctx context.Context, q sqlite.Querier, lineID string) ([]domain.WorkOrder, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+orderColumns+` FROM work_orders WHERE line_id=? AND status IN (?,?,?) ORDER BY id`,
		lineID, string(domain.OrderIsolated), string(domain.OrderInProgress), string(domain.OrderTimeout))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.WorkOrder{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, o)
	}
	return items, rows.Err()
}

// Overdue 列出截止时间早于 now 的活动工单（检修超时作业使用）。
func (WorkOrderRepo) Overdue(ctx context.Context, q sqlite.Querier, now time.Time) ([]domain.WorkOrder, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+orderColumns+` FROM work_orders WHERE status IN (?,?) AND deadline_at < ? ORDER BY id`,
		string(domain.OrderIsolated), string(domain.OrderInProgress), fmtTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.WorkOrder{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, o)
	}
	return items, rows.Err()
}

// MarkTimeout 将工单置为超时（作业事务内使用），返回受影响行数。
func (WorkOrderRepo) MarkTimeout(ctx context.Context, q sqlite.Querier, id string, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE work_orders SET status=?, version=version+1, updated_at=?
		 WHERE id=? AND status IN (?,?)`,
		string(domain.OrderTimeout), fmtTime(now), id,
		string(domain.OrderIsolated), string(domain.OrderInProgress))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListPage 按 id 游标稳定分页列出线路工单，可按状态过滤。
func (WorkOrderRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int, status string) (Page[domain.WorkOrder], error) {
	query := `SELECT ` + orderColumns + ` FROM work_orders WHERE line_id=? AND id > ?`
	args := []any{lineID, cursor}
	if status != "" {
		query += ` AND status=?`
		args = append(args, status)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Page[domain.WorkOrder]{}, err
	}
	defer rows.Close()
	items := []domain.WorkOrder{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return Page[domain.WorkOrder]{}, err
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.WorkOrder]{}, err
	}
	return trimPage(items, limit, func(o domain.WorkOrder) string { return o.ID }), nil
}

// AllForCrewConflict 列出全部活动工单，供班组资源冲突分析。
func (WorkOrderRepo) AllOpenOrders(ctx context.Context, q sqlite.Querier) ([]domain.WorkOrder, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+orderColumns+` FROM work_orders WHERE status IN (?,?) ORDER BY crew, id`,
		string(domain.OrderIsolated), string(domain.OrderInProgress))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.WorkOrder{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, o)
	}
	return items, rows.Err()
}

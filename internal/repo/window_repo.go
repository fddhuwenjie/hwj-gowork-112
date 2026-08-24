package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// WindowRepo 为运行窗口仓储，snapshot 列保存冻结的环境与设备快照 JSON。
type WindowRepo struct{}

const windowColumns = `id, line_id, planned_start, planned_end, status, snapshot,
	close_reason, opened_at, closed_at, version, created_at, updated_at`

// scanWindow 扫描一行窗口记录并反序列化快照。
func scanWindow(row interface{ Scan(...any) error }) (domain.Window, error) {
	var w domain.Window
	var plannedStart, plannedEnd, snapshot, created, updated string
	var openedAt, closedAt sql.NullString
	err := row.Scan(&w.ID, &w.LineID, &plannedStart, &plannedEnd, &w.Status, &snapshot,
		&w.CloseReason, &openedAt, &closedAt, &w.Version, &created, &updated)
	if err != nil {
		return w, err
	}
	if err := json.Unmarshal([]byte(snapshot), &w.Snapshot); err != nil {
		return w, err
	}
	if w.PlannedStart, err = parseTime(plannedStart); err != nil {
		return w, err
	}
	if w.PlannedEnd, err = parseTime(plannedEnd); err != nil {
		return w, err
	}
	if w.OpenedAt, err = scanTimePtr(openedAt); err != nil {
		return w, err
	}
	if w.ClosedAt, err = scanTimePtr(closedAt); err != nil {
		return w, err
	}
	if w.CreatedAt, err = parseTime(created); err != nil {
		return w, err
	}
	w.UpdatedAt, err = parseTime(updated)
	return w, err
}

// Insert 插入新窗口。
func (WindowRepo) Insert(ctx context.Context, q sqlite.Querier, w domain.Window) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO windows(`+windowColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		w.ID, w.LineID, fmtTime(w.PlannedStart), fmtTime(w.PlannedEnd), string(w.Status),
		mustJSON(w.Snapshot), w.CloseReason, fmtTimePtr(w.OpenedAt), fmtTimePtr(w.ClosedAt),
		w.Version, fmtTime(w.CreatedAt), fmtTime(w.UpdatedAt))
	return err
}

// Get 按 id 查询窗口。
func (WindowRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.Window, error) {
	return scanWindow(q.QueryRowContext(ctx,
		`SELECT `+windowColumns+` FROM windows WHERE id=?`, id))
}

// CheckOpenTransition 统一校验窗口是否允许进入运营中状态。
// 仅 planned 允许开窗；cancelled 为自动取消后的终态，迟到开窗请求必须拒绝
// 且不得改动其状态（参见 docs/state-machine.md 与窗口临期自动取消作业）。
func (WindowRepo) CheckOpenTransition(id string, status domain.WindowStatus) error {
	return domain.CheckWindowTransition(id, status, domain.WindowOpen)
}

// UpdateStatus 以乐观锁推进窗口状态机，返回受影响行数。
func (WindowRepo) UpdateStatus(ctx context.Context, q sqlite.Querier, w domain.Window, expectVersion int) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE windows SET status=?, close_reason=?, opened_at=?, closed_at=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		string(w.Status), w.CloseReason, fmtTimePtr(w.OpenedAt), fmtTimePtr(w.ClosedAt),
		fmtTime(w.UpdatedAt), w.ID, expectVersion)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// OpenForLine 查询线路当前运营中的窗口，不存在返回 sql.ErrNoRows。
func (WindowRepo) OpenForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.Window, error) {
	return scanWindow(q.QueryRowContext(ctx,
		`SELECT `+windowColumns+` FROM windows WHERE line_id=? AND status=? ORDER BY id DESC LIMIT 1`,
		lineID, string(domain.WindowOpen)))
}

// HasOpenOrPlannedOverlap 判断线路在 [start,end] 内是否存在计划或运营中的窗口。
func (WindowRepo) HasOpenOrPlannedOverlap(ctx context.Context, q sqlite.Querier, lineID string, start, end time.Time) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM windows WHERE line_id=? AND status IN (?,?)
		 AND planned_start < ? AND planned_end > ?`,
		lineID, string(domain.WindowPlanned), string(domain.WindowOpen),
		fmtTime(end), fmtTime(start)).Scan(&n)
	return n > 0, err
}

// ListPage 按 id 游标稳定分页列出线路窗口，可按状态过滤。
func (WindowRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int, status string) (Page[domain.Window], error) {
	query := `SELECT ` + windowColumns + ` FROM windows WHERE line_id=? AND id > ?`
	args := []any{lineID, cursor}
	if status != "" {
		query += ` AND status=?`
		args = append(args, status)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Page[domain.Window]{}, err
	}
	defer rows.Close()
	items := []domain.Window{}
	for rows.Next() {
		w, err := scanWindow(rows)
		if err != nil {
			return Page[domain.Window]{}, err
		}
		items = append(items, w)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Window]{}, err
	}
	return trimPage(items, limit, func(w domain.Window) string { return w.ID }), nil
}

// OpenPastEnd 列出计划结束时间早于 now 的运营中窗口（窗口临期作业使用）。
func (WindowRepo) OpenPastEnd(ctx context.Context, q sqlite.Querier, now time.Time) ([]domain.Window, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+windowColumns+` FROM windows WHERE status=? AND planned_end < ? ORDER BY id`,
		string(domain.WindowOpen), fmtTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Window{}
	for rows.Next() {
		w, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

// PlannedNearStart 列出计划开始时间在 [from,to] 内的计划窗口（临期预警使用）。
func (WindowRepo) PlannedNearStart(ctx context.Context, q sqlite.Querier, from, to time.Time) ([]domain.Window, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+windowColumns+` FROM windows WHERE status=? AND planned_start>=? AND planned_start<=? ORDER BY id`,
		string(domain.WindowPlanned), fmtTime(from), fmtTime(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Window{}
	for rows.Next() {
		w, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

// PlannedPastEnd 列出计划结束时间早于 now 的计划窗口（自动取消使用）。
func (WindowRepo) PlannedPastEnd(ctx context.Context, q sqlite.Querier, now time.Time) ([]domain.Window, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+windowColumns+` FROM windows WHERE status=? AND planned_end < ? ORDER BY id`,
		string(domain.WindowPlanned), fmtTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Window{}
	for rows.Next() {
		w, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

// LastAbnormalClosed 查询线路最近一次异常关闭的窗口，不存在返回 sql.ErrNoRows。
func (WindowRepo) LastAbnormalClosed(ctx context.Context, q sqlite.Querier, lineID string) (domain.Window, error) {
	return scanWindow(q.QueryRowContext(ctx,
		`SELECT `+windowColumns+` FROM windows WHERE line_id=? AND status=? ORDER BY closed_at DESC LIMIT 1`,
		lineID, string(domain.WindowAbnormalClosed)))
}

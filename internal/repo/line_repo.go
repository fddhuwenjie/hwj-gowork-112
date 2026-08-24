package repo

import (
	"context"
	"database/sql"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// LineRepo 为索道线路仓储。
type LineRepo struct{}

// scanLine 扫描一行线路记录。
func scanLine(row interface{ Scan(...any) error }) (domain.Line, error) {
	var l domain.Line
	var created, updated string
	err := row.Scan(&l.ID, &l.Code, &l.Name, &l.Region, &l.Status,
		&l.RecheckRequired, &l.Version, &created, &updated)
	if err != nil {
		return l, err
	}
	if l.CreatedAt, err = parseTime(created); err != nil {
		return l, err
	}
	l.UpdatedAt, err = parseTime(updated)
	return l, err
}

const lineColumns = "id, code, name, region, status, recheck_required, version, created_at, updated_at"

// Insert 插入新线路。
func (LineRepo) Insert(ctx context.Context, q sqlite.Querier, l domain.Line) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO lines(`+lineColumns+`) VALUES(?,?,?,?,?,?,?,?,?)`,
		l.ID, l.Code, l.Name, l.Region, string(l.Status),
		l.RecheckRequired, l.Version, fmtTime(l.CreatedAt), fmtTime(l.UpdatedAt))
	return err
}

// Get 按 id 查询线路。
func (LineRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.Line, error) {
	return scanLine(q.QueryRowContext(ctx,
		`SELECT `+lineColumns+` FROM lines WHERE id=?`, id))
}

// UpdateStatus 以乐观锁更新线路状态与复检标记，返回受影响行数。
func (LineRepo) UpdateStatus(ctx context.Context, q sqlite.Querier, id string, status domain.LineStatus, version int, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE lines SET status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(status), fmtTime(now), id, version)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetRecheckRequired 更新线路的“必须关联复检”标记（在事务内调用）。
func (LineRepo) SetRecheckRequired(ctx context.Context, q sqlite.Querier, id string, required bool, now time.Time) error {
	v := 0
	if required {
		v = 1
	}
	_, err := q.ExecContext(ctx,
		`UPDATE lines SET recheck_required=?, updated_at=? WHERE id=?`, v, fmtTime(now), id)
	return err
}

// List 按 id 游标稳定分页列出线路，可按状态过滤。
func (LineRepo) List(ctx context.Context, q sqlite.Querier, cursor string, limit int, status string) (Page[domain.Line], error) {
	query := `SELECT ` + lineColumns + ` FROM lines WHERE id > ?`
	args := []any{cursor}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Page[domain.Line]{}, err
	}
	defer rows.Close()
	items := []domain.Line{}
	for rows.Next() {
		l, err := scanLine(rows)
		if err != nil {
			return Page[domain.Line]{}, err
		}
		items = append(items, l)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Line]{}, err
	}
	return trimPage(items, limit, func(l domain.Line) string { return l.ID }), nil
}

// ListActive 列出全部运营中线路（后台作业使用，不分页）。
func (LineRepo) ListActive(ctx context.Context, q sqlite.Querier) ([]domain.Line, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+lineColumns+` FROM lines WHERE status=? ORDER BY id`, string(domain.LineActive))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Line{}
	for rows.Next() {
		l, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return items, rows.Err()
}

// ListWithPermitDecisions 返回已经形成许可决定快照的线路。
func (LineRepo) ListWithPermitDecisions(ctx context.Context, q sqlite.Querier) ([]domain.Line, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT `+lineColumns+` FROM lines JOIN permits ON permits.line_id=lines.id ORDER BY lines.id`)
	if err != nil { return nil, err }
	defer rows.Close()
	items := []domain.Line{}
	for rows.Next() {
		line, err := scanLine(rows)
		if err != nil { return nil, err }
		items = append(items, line)
	}
	return items, rows.Err()
}

// Exists 判断线路是否存在。
func (LineRepo) Exists(ctx context.Context, q sqlite.Querier, id string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM lines WHERE id=?`, id).Scan(&n)
	return n > 0, err
}

// 确保 sql 包被引用（NullString 在其它文件使用）。
var _ = sql.ErrNoRows

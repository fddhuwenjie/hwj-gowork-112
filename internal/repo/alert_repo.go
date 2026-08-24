package repo

import (
	"context"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// AlertRepo 为天气与运维预警仓储。
type AlertRepo struct{}

// Insert 插入预警记录。
func (AlertRepo) Insert(ctx context.Context, q sqlite.Querier, a domain.Alert) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO alerts(id, line_id, kind, level, message, created_at) VALUES(?,?,?,?,?,?)`,
		a.ID, a.LineID, a.Kind, string(a.Level), a.Message, fmtTime(a.CreatedAt))
	return err
}

// RecentExists 判断线路在 since 之后是否已存在同类预警（预警去重使用）。
func (AlertRepo) RecentExists(ctx context.Context, q sqlite.Querier, lineID, kind string, since time.Time) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM alerts WHERE line_id=? AND kind=? AND created_at>=?`,
		lineID, kind, fmtTime(since)).Scan(&n)
	return n > 0, err
}

// ListPage 按 id 游标稳定分页列出线路预警。
func (AlertRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.Alert], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, line_id, kind, level, message, created_at FROM alerts
		 WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`, lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.Alert]{}, err
	}
	defer rows.Close()
	items := []domain.Alert{}
	for rows.Next() {
		var a domain.Alert
		var created string
		if err := rows.Scan(&a.ID, &a.LineID, &a.Kind, &a.Level, &a.Message, &created); err != nil {
			return Page[domain.Alert]{}, err
		}
		if a.CreatedAt, err = parseTime(created); err != nil {
			return Page[domain.Alert]{}, err
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Alert]{}, err
	}
	return trimPage(items, limit, func(a domain.Alert) string { return a.ID }), nil
}

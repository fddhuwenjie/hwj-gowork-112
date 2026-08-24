package repo

import (
	"context"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// AuditRepo 为审计事件仓储。
type AuditRepo struct{}

// Insert 在调用方事务内插入审计事件，保证审计与业务写入同生共死。
func (AuditRepo) Insert(ctx context.Context, q sqlite.Querier, e domain.AuditEvent) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO audit_events(id, entity, entity_id, action, actor, payload, created_at) VALUES(?,?,?,?,?,?,?)`,
		e.ID, e.Entity, e.EntityID, e.Action, e.Actor, e.Payload, fmtTime(e.CreatedAt))
	return err
}

// List 按 id 游标稳定分页查询审计事件，可按实体与实体 id 过滤。
func (AuditRepo) List(ctx context.Context, q sqlite.Querier, entity, entityID, cursor string, limit int) (Page[domain.AuditEvent], error) {
	query := `SELECT id, entity, entity_id, action, actor, payload, created_at FROM audit_events WHERE id > ?`
	args := []any{cursor}
	if entity != "" {
		query += ` AND entity=?`
		args = append(args, entity)
	}
	if entityID != "" {
		query += ` AND entity_id=?`
		args = append(args, entityID)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Page[domain.AuditEvent]{}, err
	}
	defer rows.Close()
	items := []domain.AuditEvent{}
	for rows.Next() {
		var e domain.AuditEvent
		var created string
		if err := rows.Scan(&e.ID, &e.Entity, &e.EntityID, &e.Action, &e.Actor, &e.Payload, &created); err != nil {
			return Page[domain.AuditEvent]{}, err
		}
		if e.CreatedAt, err = parseTime(created); err != nil {
			return Page[domain.AuditEvent]{}, err
		}
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.AuditEvent]{}, err
	}
	return trimPage(items, limit, func(e domain.AuditEvent) string { return e.ID }), nil
}

package repo

import (
	"context"
	"database/sql"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// ShutdownRepo 为停运命令与停运封锁仓储。
type ShutdownRepo struct{}

// InsertCommand 插入停运命令，idempotency_key 唯一约束保证重复命令不会产生第二次执行。
func (ShutdownRepo) InsertCommand(ctx context.Context, q sqlite.Querier, c domain.ShutdownCommand) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO shutdown_commands(id, line_id, idempotency_key, reason, created_at) VALUES(?,?,?,?,?)`,
		c.ID, c.LineID, c.IdempotencyKey, c.Reason, fmtTime(c.CreatedAt))
	return err
}

// CommandByKey 按幂等键查询停运命令。
func (ShutdownRepo) CommandByKey(ctx context.Context, q sqlite.Querier, key string) (domain.ShutdownCommand, error) {
	var c domain.ShutdownCommand
	var created string
	err := q.QueryRowContext(ctx,
		`SELECT id, line_id, idempotency_key, reason, created_at FROM shutdown_commands WHERE idempotency_key=?`,
		key).Scan(&c.ID, &c.LineID, &c.IdempotencyKey, &c.Reason, &created)
	if err != nil {
		return c, err
	}
	c.CreatedAt, err = parseTime(created)
	return c, err
}

// ListCommands 按 id 游标稳定分页列出线路停运命令。
func (ShutdownRepo) ListCommands(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.ShutdownCommand], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, line_id, idempotency_key, reason, created_at FROM shutdown_commands
		 WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`, lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.ShutdownCommand]{}, err
	}
	defer rows.Close()
	items := []domain.ShutdownCommand{}
	for rows.Next() {
		var c domain.ShutdownCommand
		var created string
		if err := rows.Scan(&c.ID, &c.LineID, &c.IdempotencyKey, &c.Reason, &created); err != nil {
			return Page[domain.ShutdownCommand]{}, err
		}
		if c.CreatedAt, err = parseTime(created); err != nil {
			return Page[domain.ShutdownCommand]{}, err
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.ShutdownCommand]{}, err
	}
	return trimPage(items, limit, func(c domain.ShutdownCommand) string { return c.ID }), nil
}

// InsertLockout 插入停运封锁。
func (ShutdownRepo) InsertLockout(ctx context.Context, q sqlite.Querier, l domain.Lockout) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO lockouts(id, line_id, command_id, active, released_at, created_at) VALUES(?,?,?,?,?,?)`,
		l.ID, l.LineID, l.CommandID, boolToInt(l.Active), fmtTimePtr(l.ReleasedAt), fmtTime(l.CreatedAt))
	return err
}

// ActiveLockoutForLine 查询线路当前活动封锁，不存在返回 sql.ErrNoRows。
func (ShutdownRepo) ActiveLockoutForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.Lockout, error) {
	var l domain.Lockout
	var created string
	var releasedAt sql.NullString
	var active int
	err := q.QueryRowContext(ctx,
		`SELECT id, line_id, command_id, active, released_at, created_at FROM lockouts
		 WHERE line_id=? AND active=1 ORDER BY id DESC LIMIT 1`, lineID).
		Scan(&l.ID, &l.LineID, &l.CommandID, &active, &releasedAt, &created)
	if err != nil {
		return l, err
	}
	l.Active = active == 1
	if l.ReleasedAt, err = scanTimePtr(releasedAt); err != nil {
		return l, err
	}
	l.CreatedAt, err = parseTime(created)
	return l, err
}

// GetLockout 按 id 查询封锁。
func (ShutdownRepo) GetLockout(ctx context.Context, q sqlite.Querier, id string) (domain.Lockout, error) {
	var l domain.Lockout
	var created string
	var releasedAt sql.NullString
	var active int
	err := q.QueryRowContext(ctx,
		`SELECT id, line_id, command_id, active, released_at, created_at FROM lockouts WHERE id=?`, id).
		Scan(&l.ID, &l.LineID, &l.CommandID, &active, &releasedAt, &created)
	if err != nil {
		return l, err
	}
	l.Active = active == 1
	if l.ReleasedAt, err = scanTimePtr(releasedAt); err != nil {
		return l, err
	}
	l.CreatedAt, err = parseTime(created)
	return l, err
}

// ReleaseLockout 解除封锁：仅当当前 active=1 时落库置位为已解除，
// 返回受影响行数。重复解除因 active 已为 0 而不匹配任何行，返回 0。
// 加 active=1 谓词是为了让受影响行数成为可靠的“是否本次真正解除”信号——
// modernc.org/sqlite 对仅写回原值的 UPDATE 仍计 1 行受影响，
// 单纯依赖该计数无法区分重复解除。
func (ShutdownRepo) ReleaseLockout(ctx context.Context, q sqlite.Querier, id string, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE lockouts SET active=0, released_at=? WHERE id=? AND active=1`,
		fmtTime(now), id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListLockouts 按 id 游标稳定分页列出线路封锁。
func (ShutdownRepo) ListLockouts(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.Lockout], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, line_id, command_id, active, released_at, created_at FROM lockouts
		 WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`, lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.Lockout]{}, err
	}
	defer rows.Close()
	items := []domain.Lockout{}
	for rows.Next() {
		var l domain.Lockout
		var created string
		var releasedAt sql.NullString
		var active int
		if err := rows.Scan(&l.ID, &l.LineID, &l.CommandID, &active, &releasedAt, &created); err != nil {
			return Page[domain.Lockout]{}, err
		}
		l.Active = active == 1
		if l.ReleasedAt, err = scanTimePtr(releasedAt); err != nil {
			return Page[domain.Lockout]{}, err
		}
		if l.CreatedAt, err = parseTime(created); err != nil {
			return Page[domain.Lockout]{}, err
		}
		items = append(items, l)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Lockout]{}, err
	}
	return trimPage(items, limit, func(l domain.Lockout) string { return l.ID }), nil
}

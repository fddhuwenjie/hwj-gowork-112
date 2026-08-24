package repo

import (
	"context"
	"database/sql"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// RuleRepo 为风雪规则版本仓储。
type RuleRepo struct{}

const ruleColumns = `id, line_id, version_no, wind_warn_ms, wind_stop_ms,
	visibility_warn_m, visibility_stop_m, snowfall_warn_cm, snowfall_stop_cm,
	max_load_pct, status, enabled_at, version, created_at, updated_at`

// scanRule 扫描一行规则记录。
func scanRule(row interface{ Scan(...any) error }) (domain.RuleVersion, error) {
	var r domain.RuleVersion
	var enabledAt sql.NullString
	var created, updated string
	err := row.Scan(&r.ID, &r.LineID, &r.VersionNo, &r.WindWarnMs, &r.WindStopMs,
		&r.VisibilityWarnM, &r.VisibilityStopM, &r.SnowfallWarnCm, &r.SnowfallStopCm,
		&r.MaxLoadPct, &r.Status, &enabledAt, &r.Version, &created, &updated)
	if err != nil {
		return r, err
	}
	if r.EnabledAt, err = scanTimePtr(enabledAt); err != nil {
		return r, err
	}
	if r.CreatedAt, err = parseTime(created); err != nil {
		return r, err
	}
	r.UpdatedAt, err = parseTime(updated)
	return r, err
}

// Insert 插入新规则版本。
func (RuleRepo) Insert(ctx context.Context, q sqlite.Querier, r domain.RuleVersion) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO rule_versions(`+ruleColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.LineID, r.VersionNo, r.WindWarnMs, r.WindStopMs,
		r.VisibilityWarnM, r.VisibilityStopM, r.SnowfallWarnCm, r.SnowfallStopCm,
		r.MaxLoadPct, string(r.Status), fmtTimePtr(r.EnabledAt),
		r.Version, fmtTime(r.CreatedAt), fmtTime(r.UpdatedAt))
	return err
}

// Get 按 id 查询规则版本。
func (RuleRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.RuleVersion, error) {
	return scanRule(q.QueryRowContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_versions WHERE id=?`, id))
}

// EnabledForLine 查询线路当前启用的规则版本，不存在时返回 sql.ErrNoRows。
func (RuleRepo) EnabledForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.RuleVersion, error) {
	return scanRule(q.QueryRowContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_versions WHERE line_id=? AND status=? ORDER BY version_no DESC LIMIT 1`,
		lineID, string(domain.RuleEnabled)))
}

// MaxVersionNo 查询线路当前最大规则版本号。
func (RuleRepo) MaxVersionNo(ctx context.Context, q sqlite.Querier, lineID string) (int, error) {
	var n sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT MAX(version_no) FROM rule_versions WHERE line_id=?`, lineID).Scan(&n)
	if err != nil {
		return 0, err
	}
	return int(n.Int64), nil
}

// DisableAll 在事务内停用线路全部已启用规则（启用新规则前调用）。
func (RuleRepo) DisableAll(ctx context.Context, q sqlite.Querier, lineID, nowStr string) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE rule_versions SET status=?, version=version+1, updated_at=? WHERE line_id=? AND status=?`,
		string(domain.RuleDisabled), nowStr, lineID, string(domain.RuleEnabled))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Enable 以乐观锁启用指定规则版本，返回受影响行数。
func (RuleRepo) Enable(ctx context.Context, q sqlite.Querier, id string, version int, nowStr string) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE rule_versions SET status=?, enabled_at=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(domain.RuleEnabled), nowStr, nowStr, id, version)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListPage 按 id 游标稳定分页列出线路规则版本。
func (RuleRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.RuleVersion], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_versions WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.RuleVersion]{}, err
	}
	defer rows.Close()
	items := []domain.RuleVersion{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return Page[domain.RuleVersion]{}, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.RuleVersion]{}, err
	}
	return trimPage(items, limit, func(r domain.RuleVersion) string { return r.ID }), nil
}

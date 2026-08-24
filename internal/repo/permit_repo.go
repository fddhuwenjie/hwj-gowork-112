package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// PermitRepo 为复开许可仓储。
type PermitRepo struct{}

const permitColumns = `id, line_id, load_test_id, round_id, confirmation_id, status,
	conditions, issued_at, expires_at, version, created_at, updated_at`

// scanPermit 扫描一行许可记录并反序列化条件快照。
func scanPermit(row interface{ Scan(...any) error }) (domain.Permit, error) {
	var p domain.Permit
	var conditions, created, updated string
	var issuedAt, expiresAt sql.NullString
	err := row.Scan(&p.ID, &p.LineID, &p.LoadTestID, &p.RoundID, &p.ConfirmationID,
		&p.Status, &conditions, &issuedAt, &expiresAt, &p.Version, &created, &updated)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(conditions), &p.Conditions); err != nil {
		return p, err
	}
	if p.IssuedAt, err = scanTimePtr(issuedAt); err != nil {
		return p, err
	}
	if p.ExpiresAt, err = scanTimePtr(expiresAt); err != nil {
		return p, err
	}
	if p.CreatedAt, err = parseTime(created); err != nil {
		return p, err
	}
	p.UpdatedAt, err = parseTime(updated)
	return p, err
}

// Insert 在事务内插入复开许可（载荷试验通过同事务生成）。
func (PermitRepo) Insert(ctx context.Context, q sqlite.Querier, p domain.Permit) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO permits(`+permitColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.LineID, p.LoadTestID, p.RoundID, p.ConfirmationID, string(p.Status),
		mustJSON(p.Conditions), fmtTimePtr(p.IssuedAt), fmtTimePtr(p.ExpiresAt),
		p.Version, fmtTime(p.CreatedAt), fmtTime(p.UpdatedAt))
	return err
}

// Get 按 id 查询许可。
func (PermitRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.Permit, error) {
	return scanPermit(q.QueryRowContext(ctx,
		`SELECT `+permitColumns+` FROM permits WHERE id=?`, id))
}

// Update 以乐观锁更新许可状态与条件快照，返回受影响行数。
func (PermitRepo) Update(ctx context.Context, q sqlite.Querier, p domain.Permit, expectVersion int) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE permits SET status=?, conditions=?, load_test_id=?, round_id=?, confirmation_id=?,
		 issued_at=?, expires_at=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(p.Status), mustJSON(p.Conditions), p.LoadTestID, p.RoundID, p.ConfirmationID,
		fmtTimePtr(p.IssuedAt), fmtTimePtr(p.ExpiresAt), fmtTime(p.UpdatedAt),
		p.ID, expectVersion)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListPage 按 id 游标稳定分页列出线路许可，可按状态过滤。
func (PermitRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int, status string) (Page[domain.Permit], error) {
	query := `SELECT ` + permitColumns + ` FROM permits WHERE line_id=? AND id > ?`
	args := []any{lineID, cursor}
	if status != "" {
		query += ` AND status=?`
		args = append(args, status)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Page[domain.Permit]{}, err
	}
	defer rows.Close()
	items := []domain.Permit{}
	for rows.Next() {
		p, err := scanPermit(rows)
		if err != nil {
			return Page[domain.Permit]{}, err
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Permit]{}, err
	}
	return trimPage(items, limit, func(p domain.Permit) string { return p.ID }), nil
}

// LatestIssuedForLine 查询线路最新已签发许可，不存在返回 sql.ErrNoRows。
func (PermitRepo) LatestIssuedForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.Permit, error) {
	return scanPermit(q.QueryRowContext(ctx,
		`SELECT `+permitColumns+` FROM permits WHERE line_id=? AND status=? ORDER BY id DESC LIMIT 1`,
		lineID, string(domain.PermitIssued)))
}

// LatestDecisionWatermarkForLine 返回线路复开决策水位线：最新已形成复开结论
// （待复核或已签发）许可的条件评估时间。用于判定迟到气象数据——任何观测时间
// 不晚于该水位线、且在水印之后才补录到达的数据均视为迟到；不存在返回 nil。
// 注意：待复核许可在生成时即由 EvaluateConditions 固化了 evaluated_at，
// 已构成不可被迟到数据推翻的复开结论，故须与已签发许可一并计入水位线。
func (PermitRepo) LatestDecisionWatermarkForLine(ctx context.Context, q sqlite.Querier, lineID string) (*time.Time, error) {
	var s sql.NullString
	err := q.QueryRowContext(ctx,
		`SELECT MAX(json_extract(conditions, '$.evaluated_at')) FROM permits
		 WHERE line_id=? AND status IN (?, ?)`,
		lineID, string(domain.PermitPending), string(domain.PermitIssued)).Scan(&s)
	if err != nil {
		return nil, err
	}
	if !s.Valid || s.String == "" {
		return nil, nil
	}
	t, err := parseTime(s.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// IssuedExpired 列出发签时间早于 now 的已签发许可（许可到期作业使用）。
func (PermitRepo) IssuedExpired(ctx context.Context, q sqlite.Querier, now time.Time) ([]domain.Permit, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+permitColumns+` FROM permits WHERE status=? AND expires_at IS NOT NULL AND expires_at < ? ORDER BY id`,
		string(domain.PermitIssued), fmtTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Permit{}
	for rows.Next() {
		p, err := scanPermit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// MarkExpired 将许可置为到期（作业事务内使用），返回受影响行数。
func (PermitRepo) MarkExpired(ctx context.Context, q sqlite.Querier, id string, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE permits SET status=?, version=version+1, updated_at=? WHERE id=? AND status=?`,
		string(domain.PermitExpired), fmtTime(now), id, string(domain.PermitIssued))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

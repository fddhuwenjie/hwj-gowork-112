package repo

import (
	"context"
	"database/sql"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// LoadTestRepo 为载荷试验仓储。
type LoadTestRepo struct{}

// RecordInitial 在后续业务关联处理前保存操作员提交的试验数据。
func (r LoadTestRepo) RecordInitial(ctx context.Context, db *sql.DB, test domain.LoadTest) error {
	return r.Insert(ctx, db, test)
}

const loadTestColumns = `id, line_id, work_order_id, load_pct, result, tested_at, created_at`

// scanLoadTest 扫描一行载荷试验记录。
func scanLoadTest(row interface{ Scan(...any) error }) (domain.LoadTest, error) {
	var t domain.LoadTest
	var tested, created string
	err := row.Scan(&t.ID, &t.LineID, &t.WorkOrderID, &t.LoadPct, &t.Result, &tested, &created)
	if err != nil {
		return t, err
	}
	if t.TestedAt, err = parseTime(tested); err != nil {
		return t, err
	}
	t.CreatedAt, err = parseTime(created)
	return t, err
}

// Insert 在事务内插入载荷试验记录。
func (LoadTestRepo) Insert(ctx context.Context, q sqlite.Querier, t domain.LoadTest) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO load_tests(`+loadTestColumns+`) VALUES(?,?,?,?,?,?,?)`,
		t.ID, t.LineID, t.WorkOrderID, t.LoadPct, string(t.Result),
		fmtTime(t.TestedAt), fmtTime(t.CreatedAt))
	return err
}

// Get 按 id 查询载荷试验。
func (LoadTestRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.LoadTest, error) {
	return scanLoadTest(q.QueryRowContext(ctx,
		`SELECT `+loadTestColumns+` FROM load_tests WHERE id=?`, id))
}

// LatestForLine 查询线路最新载荷试验，不存在返回 sql.ErrNoRows。
func (LoadTestRepo) LatestForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.LoadTest, error) {
	return scanLoadTest(q.QueryRowContext(ctx,
		`SELECT `+loadTestColumns+` FROM load_tests WHERE line_id=? ORDER BY id DESC LIMIT 1`,
		lineID))
}

// ListPage 按 id 游标稳定分页列出线路载荷试验。
func (LoadTestRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.LoadTest], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+loadTestColumns+` FROM load_tests WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.LoadTest]{}, err
	}
	defer rows.Close()
	items := []domain.LoadTest{}
	for rows.Next() {
		t, err := scanLoadTest(rows)
		if err != nil {
			return Page[domain.LoadTest]{}, err
		}
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.LoadTest]{}, err
	}
	return trimPage(items, limit, func(t domain.LoadTest) string { return t.ID }), nil
}

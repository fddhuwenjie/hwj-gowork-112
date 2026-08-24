package repo

import (
	"context"
	"database/sql"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// InspectionRepo 为钢索巡检仓储（轮次、区段记录与异常）。
type InspectionRepo struct{}

const roundColumns = `id, line_id, kind, linked_round_id, status, sealed_at, version, created_at, updated_at`

// scanRound 扫描一行巡检轮次记录。
func scanRound(row interface{ Scan(...any) error }) (domain.InspectionRound, error) {
	var r domain.InspectionRound
	var created, updated string
	var sealedAt sql.NullString
	err := row.Scan(&r.ID, &r.LineID, &r.Kind, &r.LinkedRoundID, &r.Status,
		&sealedAt, &r.Version, &created, &updated)
	if err != nil {
		return r, err
	}
	if r.SealedAt, err = scanTimePtr(sealedAt); err != nil {
		return r, err
	}
	if r.CreatedAt, err = parseTime(created); err != nil {
		return r, err
	}
	r.UpdatedAt, err = parseTime(updated)
	return r, err
}

// InsertRound 插入新巡检轮次。
func (InspectionRepo) InsertRound(ctx context.Context, q sqlite.Querier, r domain.InspectionRound) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO inspection_rounds(`+roundColumns+`) VALUES(?,?,?,?,?,?,?,?,?)`,
		r.ID, r.LineID, string(r.Kind), r.LinkedRoundID, string(r.Status),
		fmtTimePtr(r.SealedAt), r.Version, fmtTime(r.CreatedAt), fmtTime(r.UpdatedAt))
	return err
}

// GetRound 按 id 查询轮次。
func (InspectionRepo) GetRound(ctx context.Context, q sqlite.Querier, id string) (domain.InspectionRound, error) {
	return scanRound(q.QueryRowContext(ctx,
		`SELECT `+roundColumns+` FROM inspection_rounds WHERE id=?`, id))
}

// LatestRoundForLine 查询线路最新轮次，不存在返回 sql.ErrNoRows。
func (InspectionRepo) LatestRoundForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.InspectionRound, error) {
	return scanRound(q.QueryRowContext(ctx,
		`SELECT `+roundColumns+` FROM inspection_rounds WHERE line_id=? ORDER BY id DESC LIMIT 1`,
		lineID))
}

// LatestSealedRoundForLine 查询线路最新已封存轮次，不存在返回 sql.ErrNoRows。
func (InspectionRepo) LatestSealedRoundForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.InspectionRound, error) {
	return scanRound(q.QueryRowContext(ctx,
		`SELECT `+roundColumns+` FROM inspection_rounds WHERE line_id=? AND status=? ORDER BY id DESC LIMIT 1`,
		lineID, string(domain.RoundSealed)))
}

// SealRound 以乐观锁封存轮次（在事务内调用），返回受影响行数。
func (InspectionRepo) SealRound(ctx context.Context, q sqlite.Querier, id string, version int, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE inspection_rounds SET status=?, sealed_at=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		string(domain.RoundSealed), fmtTime(now), fmtTime(now), id, version)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListRounds 按 id 游标稳定分页列出线路轮次。
func (InspectionRepo) ListRounds(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.InspectionRound], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+roundColumns+` FROM inspection_rounds WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.InspectionRound]{}, err
	}
	defer rows.Close()
	items := []domain.InspectionRound{}
	for rows.Next() {
		r, err := scanRound(rows)
		if err != nil {
			return Page[domain.InspectionRound]{}, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.InspectionRound]{}, err
	}
	return trimPage(items, limit, func(r domain.InspectionRound) string { return r.ID }), nil
}

// InsertEntry 插入区段巡检记录，(round_id, section_id) 唯一约束防止重复巡检。
func (InspectionRepo) InsertEntry(ctx context.Context, q sqlite.Querier, e domain.InspectionEntry) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO inspection_entries(id, round_id, section_id, result, note, created_at) VALUES(?,?,?,?,?,?)`,
		e.ID, e.RoundID, e.SectionID, string(e.Result), e.Note, fmtTime(e.CreatedAt))
	return err
}

// EntriesForRound 列出轮次全部巡检记录。
func (InspectionRepo) EntriesForRound(ctx context.Context, q sqlite.Querier, roundID string) ([]domain.InspectionEntry, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, round_id, section_id, result, note, created_at FROM inspection_entries
		 WHERE round_id=? ORDER BY id`, roundID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.InspectionEntry{}
	for rows.Next() {
		var e domain.InspectionEntry
		var created string
		if err := rows.Scan(&e.ID, &e.RoundID, &e.SectionID, &e.Result, &e.Note, &created); err != nil {
			return nil, err
		}
		if e.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}

// InsertAnomaly 在事务内插入异常记录。
func (InspectionRepo) InsertAnomaly(ctx context.Context, q sqlite.Querier, a domain.Anomaly) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO anomalies(id, round_id, line_id, section_id, severity, work_order_id, created_at) VALUES(?,?,?,?,?,?,?)`,
		a.ID, a.RoundID, a.LineID, a.SectionID, a.Severity, a.WorkOrderID, fmtTime(a.CreatedAt))
	return err
}

// AnomaliesForLine 列出线路全部异常（区段风险排序使用）。
func (InspectionRepo) AnomaliesForLine(ctx context.Context, q sqlite.Querier, lineID string) ([]domain.Anomaly, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, round_id, line_id, section_id, severity, work_order_id, created_at
		 FROM anomalies WHERE line_id=? ORDER BY id`, lineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Anomaly{}
	for rows.Next() {
		var a domain.Anomaly
		var created string
		if err := rows.Scan(&a.ID, &a.RoundID, &a.LineID, &a.SectionID, &a.Severity, &a.WorkOrderID, &created); err != nil {
			return nil, err
		}
		if a.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

// CountAnomaliesBySection 按区段统计指定巡检轮次的异常数量。
func (InspectionRepo) CountAnomaliesBySection(ctx context.Context, q sqlite.Querier, lineID, roundID string) (map[string]int, error) {
	query := `SELECT section_id, COUNT(1) FROM anomalies WHERE line_id=?`
	args := []any{lineID}
	if roundID != "" {
		query += ` AND round_id=?`
		args = append(args, roundID)
	}
	query += ` GROUP BY section_id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var sectionID string
		var n int
		if err := rows.Scan(&sectionID, &n); err != nil {
			return nil, err
		}
		counts[sectionID] = n
	}
	return counts, rows.Err()
}

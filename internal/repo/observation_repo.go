package repo

import (
	"context"
	"database/sql"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// ObservationRepo 为气象观测仓储。
type ObservationRepo struct{}

const obsColumns = `id, line_id, observed_at, received_at, wind_ms, visibility_m,
	snowfall_cm, temp_c, late, seq, created_at`

// scanObservation 扫描一行观测记录。
func scanObservation(row interface{ Scan(...any) error }) (domain.Observation, error) {
	var o domain.Observation
	var observed, received, created string
	var late int
	err := row.Scan(&o.ID, &o.LineID, &observed, &received, &o.WindMs, &o.VisibilityM,
		&o.SnowfallCm, &o.TempC, &late, &o.Seq, &created)
	if err != nil {
		return o, err
	}
	if o.ObservedAt, err = parseTime(observed); err != nil {
		return o, err
	}
	if o.ReceivedAt, err = parseTime(received); err != nil {
		return o, err
	}
	if o.CreatedAt, err = parseTime(created); err != nil {
		return o, err
	}
	o.Late = late == 1
	return o, nil
}

// Insert 插入观测记录，seq 由 (line_id 维度) 自增，保证同线路次序稳定。
func (ObservationRepo) Insert(ctx context.Context, q sqlite.Querier, o domain.Observation) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO observations(`+obsColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		o.ID, o.LineID, fmtTime(o.ObservedAt), fmtTime(o.ReceivedAt), o.WindMs, o.VisibilityM,
		o.SnowfallCm, o.TempC, boolToInt(o.Late), o.Seq, fmtTime(o.CreatedAt))
	return err
}

// NextSeq 计算线路下一条观测序号。
func (ObservationRepo) NextSeq(ctx context.Context, q sqlite.Querier, lineID string) (int64, error) {
	var n sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT MAX(seq) FROM observations WHERE line_id=?`, lineID).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n.Int64 + 1, nil
}

// LatestForLine 查询线路最新一条非迟到观测。
func (ObservationRepo) LatestForLine(ctx context.Context, q sqlite.Querier, lineID string, includeLate bool) (domain.Observation, error) {
	query := `SELECT ` + obsColumns + ` FROM observations WHERE line_id=?`
	if !includeLate {
		query += ` AND late=0`
	}
	query += ` ORDER BY observed_at DESC, seq DESC LIMIT 1`
	return scanObservation(q.QueryRowContext(ctx, query, lineID))
}

// TimesInRange 查询线路截至 end 的全部非迟到观测时间（升序），供连续性校验使用。
func (ObservationRepo) TimesInRange(ctx context.Context, q sqlite.Querier, lineID string, end time.Time) ([]time.Time, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT observed_at FROM observations WHERE line_id=? AND observed_at<=? ORDER BY observed_at`,
		lineID, fmtTime(end))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	times := []time.Time{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		t, err := parseTime(s)
		if err != nil {
			return nil, err
		}
		times = append(times, t)
	}
	return times, rows.Err()
}

// RecentForLine 查询线路近 since 以来的非迟到观测。
func (ObservationRepo) RecentForLine(ctx context.Context, q sqlite.Querier, lineID string, since time.Time, maxPoints int) ([]domain.Observation, error) {
	if maxPoints < 1 {
		return []domain.Observation{}, nil
	}
	// 只读取最近 maxPoints 条后再恢复时间升序，减少趋势查询的数据量。
	rows, err := q.QueryContext(ctx,
		`SELECT `+obsColumns+` FROM (
			SELECT `+obsColumns+` FROM observations
			WHERE line_id=? AND late=0 AND observed_at>=?
			ORDER BY observed_at DESC, seq DESC LIMIT ?
		) ORDER BY observed_at, seq`,
		lineID, fmtTime(since), maxPoints)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Observation{}
	for rows.Next() {
		o, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, o)
	}
	return items, rows.Err()
}

// ListPage 按 id 游标稳定分页列出线路观测。
func (ObservationRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.Observation], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+obsColumns+` FROM observations WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.Observation]{}, err
	}
	defer rows.Close()
	items := []domain.Observation{}
	for rows.Next() {
		o, err := scanObservation(rows)
		if err != nil {
			return Page[domain.Observation]{}, err
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Observation]{}, err
	}
	return trimPage(items, limit, func(o domain.Observation) string { return o.ID }), nil
}

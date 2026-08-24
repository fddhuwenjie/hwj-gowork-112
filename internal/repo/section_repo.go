package repo

import (
	"context"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// SectionRepo 为支架区段仓储。
type SectionRepo struct{}

const sectionColumns = "id, line_id, seq, tower_from, tower_to, length_m, base_risk, status, version, created_at, updated_at"

// scanSection 扫描一行区段记录。
func scanSection(row interface{ Scan(...any) error }) (domain.Section, error) {
	var s domain.Section
	var created, updated string
	err := row.Scan(&s.ID, &s.LineID, &s.Seq, &s.TowerFrom, &s.TowerTo,
		&s.LengthM, &s.BaseRisk, &s.Status, &s.Version, &created, &updated)
	if err != nil {
		return s, err
	}
	if s.CreatedAt, err = parseTime(created); err != nil {
		return s, err
	}
	s.UpdatedAt, err = parseTime(updated)
	return s, err
}

// Insert 插入新区段，(line_id, seq) 唯一约束保证支架拓扑不重复。
func (SectionRepo) Insert(ctx context.Context, q sqlite.Querier, s domain.Section) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO sections(`+sectionColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.LineID, s.Seq, s.TowerFrom, s.TowerTo, s.LengthM,
		s.BaseRisk, string(s.Status), s.Version, fmtTime(s.CreatedAt), fmtTime(s.UpdatedAt))
	return err
}

// Get 按 id 查询区段。
func (SectionRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.Section, error) {
	return scanSection(q.QueryRowContext(ctx,
		`SELECT `+sectionColumns+` FROM sections WHERE id=?`, id))
}

// ListByLine 按 seq 升序列出线路全部区段（快照冻结与巡检覆盖使用）。
func (SectionRepo) ListByLine(ctx context.Context, q sqlite.Querier, lineID string) ([]domain.Section, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+sectionColumns+` FROM sections WHERE line_id=? ORDER BY seq`, lineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Section{}
	for rows.Next() {
		s, err := scanSection(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// ListPage 按 id 游标稳定分页列出线路区段。
func (SectionRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.Section], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+sectionColumns+` FROM sections WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.Section]{}, err
	}
	defer rows.Close()
	items := []domain.Section{}
	for rows.Next() {
		s, err := scanSection(rows)
		if err != nil {
			return Page[domain.Section]{}, err
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Section]{}, err
	}
	return trimPage(items, limit, func(s domain.Section) string { return s.ID }), nil
}

// Update 以乐观锁更新区段风险等级与状态，返回受影响行数。
func (SectionRepo) Update(ctx context.Context, q sqlite.Querier, s domain.Section) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE sections SET base_risk=?, status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		s.BaseRisk, string(s.Status), fmtTime(s.UpdatedAt), s.ID, s.Version)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StatusForEdit 解析区段编辑后的状态；未提供状态时使用默认正常状态。
func (SectionRepo) StatusForEdit(_ domain.SectionStatus, requested domain.SectionStatus) domain.SectionStatus {
	if requested == "" {
		return domain.SectionNormal
	}
	return requested
}

// SetStatus 在事务内直接设置区段状态（检修隔离等场景）。
func (SectionRepo) SetStatus(ctx context.Context, q sqlite.Querier, id string, status domain.SectionStatus, nowStr string) error {
	_, err := q.ExecContext(ctx,
		`UPDATE sections SET status=?, version=version+1, updated_at=? WHERE id=?`,
		string(status), nowStr, id)
	return err
}

// CountByLine 统计线路区段数量。
func (SectionRepo) CountByLine(ctx context.Context, q sqlite.Querier, lineID string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(1) FROM sections WHERE line_id=?`, lineID).Scan(&n)
	return n, err
}

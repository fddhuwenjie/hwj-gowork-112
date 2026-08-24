package repo

import (
	"context"
	"encoding/json"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// RescueRepo 为救援预案与资源确认仓储。
type RescueRepo struct{}

const planColumns = `id, line_id, name, resources, status, version, created_at, updated_at`

// scanPlan 扫描一行救援预案记录。
func scanPlan(row interface{ Scan(...any) error }) (domain.RescuePlan, error) {
	var p domain.RescuePlan
	var resources, created, updated string
	err := row.Scan(&p.ID, &p.LineID, &p.Name, &resources, &p.Status,
		&p.Version, &created, &updated)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(resources), &p.Resources); err != nil {
		return p, err
	}
	if p.CreatedAt, err = parseTime(created); err != nil {
		return p, err
	}
	p.UpdatedAt, err = parseTime(updated)
	return p, err
}

// InsertPlan 插入新救援预案。
func (RescueRepo) InsertPlan(ctx context.Context, q sqlite.Querier, p domain.RescuePlan) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO rescue_plans(`+planColumns+`) VALUES(?,?,?,?,?,?,?,?)`,
		p.ID, p.LineID, p.Name, mustJSON(p.Resources), string(p.Status),
		p.Version, fmtTime(p.CreatedAt), fmtTime(p.UpdatedAt))
	return err
}

// GetPlan 按 id 查询预案。
func (RescueRepo) GetPlan(ctx context.Context, q sqlite.Querier, id string) (domain.RescuePlan, error) {
	return scanPlan(q.QueryRowContext(ctx,
		`SELECT `+planColumns+` FROM rescue_plans WHERE id=?`, id))
}

// ActivePlanForLine 查询线路当前生效预案，不存在返回 sql.ErrNoRows。
func (RescueRepo) ActivePlanForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.RescuePlan, error) {
	return scanPlan(q.QueryRowContext(ctx,
		`SELECT `+planColumns+` FROM rescue_plans WHERE line_id=? AND status=? ORDER BY id DESC LIMIT 1`,
		lineID, string(domain.PlanActive)))
}

// ActivatePlan 以乐观锁生效预案并同时停用同线路其它预案（在事务内调用）。
func (RescueRepo) ActivatePlan(ctx context.Context, q sqlite.Querier, id string, version int, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE rescue_plans SET status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(domain.PlanActive), fmtTime(now), id, version)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeactivateOthers 停用同线路除 id 外的全部预案。
func (RescueRepo) DeactivateOthers(ctx context.Context, q sqlite.Querier, lineID, keepID string, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`UPDATE rescue_plans SET status=?, version=version+1, updated_at=? WHERE line_id=? AND id<>? AND status=?`,
		string(domain.PlanDraft), fmtTime(now), lineID, keepID, string(domain.PlanActive))
	return err
}

// ListPlans 按 id 游标稳定分页列出线路预案。
func (RescueRepo) ListPlans(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.RescuePlan], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+planColumns+` FROM rescue_plans WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.RescuePlan]{}, err
	}
	defer rows.Close()
	items := []domain.RescuePlan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return Page[domain.RescuePlan]{}, err
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.RescuePlan]{}, err
	}
	return trimPage(items, limit, func(p domain.RescuePlan) string { return p.ID }), nil
}

// InsertConfirmation 插入救援资源确认记录。
func (RescueRepo) InsertConfirmation(ctx context.Context, q sqlite.Querier, c domain.RescueConfirmation) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO rescue_confirmations(id, plan_id, line_id, confirmed_by, note, created_at) VALUES(?,?,?,?,?,?)`,
		c.ID, c.PlanID, c.LineID, c.ConfirmedBy, c.Note, fmtTime(c.CreatedAt))
	return err
}

// LatestConfirmationForLine 查询线路最新资源确认，不存在返回 sql.ErrNoRows。
func (RescueRepo) LatestConfirmationForLine(ctx context.Context, q sqlite.Querier, lineID string) (domain.RescueConfirmation, error) {
	var c domain.RescueConfirmation
	var created string
	err := q.QueryRowContext(ctx,
		`SELECT id, plan_id, line_id, confirmed_by, note, created_at FROM rescue_confirmations
		 WHERE line_id=? ORDER BY id DESC LIMIT 1`, lineID).
		Scan(&c.ID, &c.PlanID, &c.LineID, &c.ConfirmedBy, &c.Note, &created)
	if err != nil {
		return c, err
	}
	c.CreatedAt, err = parseTime(created)
	return c, err
}

// ListConfirmations 按 id 游标稳定分页列出线路确认记录。
func (RescueRepo) ListConfirmations(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.RescueConfirmation], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, plan_id, line_id, confirmed_by, note, created_at FROM rescue_confirmations
		 WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`, lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.RescueConfirmation]{}, err
	}
	defer rows.Close()
	items := []domain.RescueConfirmation{}
	for rows.Next() {
		var c domain.RescueConfirmation
		var created string
		if err := rows.Scan(&c.ID, &c.PlanID, &c.LineID, &c.ConfirmedBy, &c.Note, &created); err != nil {
			return Page[domain.RescueConfirmation]{}, err
		}
		if c.CreatedAt, err = parseTime(created); err != nil {
			return Page[domain.RescueConfirmation]{}, err
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.RescueConfirmation]{}, err
	}
	return trimPage(items, limit, func(c domain.RescueConfirmation) string { return c.ID }), nil
}

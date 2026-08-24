package repo

import (
	"context"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// StationRepo 为驱动站/迂回站仓储。
type StationRepo struct{}

const stationColumns = "id, line_id, kind, name, device_status, version, created_at, updated_at"

// scanStation 扫描一行站点记录。
func scanStation(row interface{ Scan(...any) error }) (domain.Station, error) {
	var s domain.Station
	var created, updated string
	err := row.Scan(&s.ID, &s.LineID, &s.Kind, &s.Name, &s.DeviceStatus,
		&s.Version, &created, &updated)
	if err != nil {
		return s, err
	}
	if s.CreatedAt, err = parseTime(created); err != nil {
		return s, err
	}
	s.UpdatedAt, err = parseTime(updated)
	return s, err
}

// Insert 插入新站点。
func (StationRepo) Insert(ctx context.Context, q sqlite.Querier, s domain.Station) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO stations(`+stationColumns+`) VALUES(?,?,?,?,?,?,?,?)`,
		s.ID, s.LineID, string(s.Kind), s.Name, string(s.DeviceStatus),
		s.Version, fmtTime(s.CreatedAt), fmtTime(s.UpdatedAt))
	return err
}

// Get 按 id 查询站点。
func (StationRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.Station, error) {
	return scanStation(q.QueryRowContext(ctx,
		`SELECT `+stationColumns+` FROM stations WHERE id=?`, id))
}

// ListByLine 列出线路全部站点（窗口快照冻结使用）。
func (StationRepo) ListByLine(ctx context.Context, q sqlite.Querier, lineID string) ([]domain.Station, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+stationColumns+` FROM stations WHERE line_id=? ORDER BY id`, lineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Station{}
	for rows.Next() {
		s, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// ListPage 按 id 游标稳定分页列出线路站点。
func (StationRepo) ListPage(ctx context.Context, q sqlite.Querier, lineID, cursor string, limit int) (Page[domain.Station], error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+stationColumns+` FROM stations WHERE line_id=? AND id > ? ORDER BY id LIMIT ?`,
		lineID, cursor, limit+1)
	if err != nil {
		return Page[domain.Station]{}, err
	}
	defer rows.Close()
	items := []domain.Station{}
	for rows.Next() {
		s, err := scanStation(rows)
		if err != nil {
			return Page[domain.Station]{}, err
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.Station]{}, err
	}
	return trimPage(items, limit, func(s domain.Station) string { return s.ID }), nil
}

// UpdateDeviceStatus 以乐观锁更新站点设备状态。
//
// version 必须为调用方在读取该站点时获得的版本号（即客户端携带的乐观锁令牌），
// 直接作为 WHERE 条件参与比较，而不是在写入前另行重读当前版本。
// 重读会引入 read-then-update 的竞态窗口，并使陈旧的客户端版本令牌被静默丢弃——
// 持有旧版本的写入将无条件成功，污染后续窗口快照冻结的设备状态。
// 乐观锁的语义是"以你看到的那一版本为准提交，期间被改过就冲突"，
// 因此令牌必须原样落到 UPDATE 的版本比较上，与 SectionRepo/LineRepo/WorkOrderRepo 一致。
// 返回受影响行数：0 表示版本不匹配，由调用方转译为 VERSION_CONFLICT。
func (StationRepo) UpdateDeviceStatus(ctx context.Context, q sqlite.Querier, id string, status domain.DeviceStatus, version int, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE stations SET device_status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(status), fmtTime(now), id, version)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

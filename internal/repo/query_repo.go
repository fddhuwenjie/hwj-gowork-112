package repo

import (
	"context"

	"sudao/internal/store/sqlite"
)

// CrewConflict 描述一对存在时间重叠且占用同一班组的检修工单。
type CrewConflict struct {
	Crew        string `json:"crew"`
	OrderAID    string `json:"order_a_id"`
	OrderALine  string `json:"order_a_line"`
	OrderBID    string `json:"order_b_id"`
	OrderBLine  string `json:"order_b_line"`
	OrderATitle string `json:"order_a_title"`
	OrderBTitle string `json:"order_b_title"`
}

// QueryRepo 为跨实体复杂查询仓储。
type QueryRepo struct{}

// CrewConflicts 查询检修班组资源冲突：
// 同一班组的两张活动工单，其占用区间 [created_at, deadline_at] 存在重叠。
func (QueryRepo) CrewConflicts(ctx context.Context, q sqlite.Querier) ([]CrewConflict, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT a.crew, a.id, a.line_id, a.title, b.id, b.line_id, b.title
		 FROM work_orders a
		 JOIN work_orders b ON a.crew = b.crew AND a.id < b.id
		 WHERE a.status IN ('isolated','in_progress')
		   AND b.status IN ('isolated','in_progress')
		   AND a.created_at < b.deadline_at
		   AND b.created_at < a.deadline_at
		 ORDER BY a.crew, a.id, b.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CrewConflict{}
	for rows.Next() {
		var c CrewConflict
		if err := rows.Scan(&c.Crew, &c.OrderAID, &c.OrderALine, &c.OrderATitle,
			&c.OrderBID, &c.OrderBLine, &c.OrderBTitle); err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// MaintenanceTimeout 检修超时扫描：
// 将超过截止时间的活动工单标记为超时，并生成预警；
// 超时工单仍处于活动状态，会继续阻断复开条件。
func (w *Workers) MaintenanceTimeout(ctx context.Context) error {
	overdue, err := repo.WorkOrders.Overdue(ctx, w.Deps.DB, w.Deps.Clock.Now())
	if err != nil {
		return err
	}
	now := w.Deps.Clock.Now()
	for _, order := range overdue {
		if err := sqlite.WithTx(ctx, w.Deps.DB, func(tx *sql.Tx) error {
			n, err := repo.WorkOrders.MarkTimeout(ctx, tx, order.ID, now)
			if err != nil {
				return err
			}
			if n == 0 {
				return nil
			}
			return repo.Alerts.Insert(ctx, tx, domain.Alert{
				ID: domain.NewID("alr", now), LineID: order.LineID,
				Kind: "maintenance.timeout", Level: domain.AlertWarn,
				Message: fmt.Sprintf("检修工单 %s（%s）已超过截止时间 %s，标记为超时",
					order.ID, order.Title, order.DeadlineAt.Format(time.RFC3339)),
				CreatedAt: now,
			})
		}); err != nil {
			return err
		}
		w.Log.Info("检修工单超时", "order", order.ID, "line", order.LineID)
	}
	return nil
}

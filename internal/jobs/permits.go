package jobs

import (
	"context"

	"sudao/internal/repo"
)

// PermitExpiry 许可到期扫描：
// 将超过有效期的已签发复开许可标记为到期；
// 到期后线路如需复开必须重新申请许可。
func (w *Workers) PermitExpiry(ctx context.Context) error {
	expired, err := repo.Permits.IssuedExpired(ctx, w.Deps.DB, w.Deps.Clock.Now())
	if err != nil {
		return err
	}
	now := w.Deps.Clock.Now()
	for _, permit := range expired {
		n, err := repo.Permits.MarkExpired(ctx, w.Deps.DB, permit.ID, now)
		if err != nil {
			return err
		}
		if n > 0 {
			w.Log.Info("复开许可到期", "permit", permit.ID, "line", permit.LineID)
		}
	}
	return nil
}

package jobs

import (
	"context"
	"fmt"
	"time"

	"sudao/internal/repo"
)

// RetryFailed 失败作业重试扫描：
// 将到达重试时间且未超过最大尝试次数的失败记录重新置为待执行，
// 由调度器的 ProcessDue 在当周期内捞起重跑。
// 作业执行记录持久化于 SQLite，服务重启后该扫描自动继续，无需外部状态。
func (w *Workers) RetryFailed(ctx context.Context) error {
	now := w.Deps.Clock.Now()
	due, err := repo.Jobs.PickDue(ctx, w.Deps.DB, now, 100)
	if err != nil {
		return err
	}
	requeued := 0
	for _, run := range due {
		if run.Kind == KindRetry {
			continue // 重试作业自身不需要被重试作业捞起
		}
		if run.Attempts >= run.MaxAttempts {
			continue
		}
		ok, err := w.requeue(ctx, run.ID, now)
		if err != nil {
			return err
		}
		if ok {
			requeued++
		}
	}
	if requeued > 0 {
		w.Log.Info("失败作业重新入队", "count", requeued)
	}
	return nil
}

// requeue 将单条失败记录重新置为待执行。
func (w *Workers) requeue(ctx context.Context, id string, now time.Time) (bool, error) {
	n, err := repo.Jobs.Requeue(ctx, w.Deps.DB, id, now)
	if err != nil {
		return false, fmt.Errorf("重新入队作业 %s 失败: %w", id, err)
	}
	return n > 0, nil
}

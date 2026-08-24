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

// WindowExpiry 运营窗口临期处理：
//  1. 计划开始临近的窗口：检查线路是否具备开窗条件（启用规则与气象锚点），缺失则预警；
//  2. 计划结束已过的运营中窗口：按气象连续性自动正常关闭或异常关闭；
//  3. 计划结束已过的计划窗口：自动取消。
func (w *Workers) WindowExpiry(ctx context.Context) error {
	now := w.Deps.Clock.Now()
	if err := w.warnNearStart(ctx, now); err != nil {
		return err
	}
	if err := w.closePastEnd(ctx, now); err != nil {
		return err
	}
	return w.cancelPastEnd(ctx, now)
}

// warnNearStart 对临近计划开始时间的窗口进行就绪检查并预警。
func (w *Workers) warnNearStart(ctx context.Context, now time.Time) error {
	wins, err := repo.Windows.PlannedNearStart(ctx, w.Deps.DB, now, now.Add(w.Deps.Cfg.WindowExpireLead))
	if err != nil {
		return err
	}
	for _, win := range wins {
		ready := true
		reason := ""
		if _, err := repo.Rules.EnabledForLine(ctx, w.Deps.DB, win.LineID); err != nil {
			ready = false
			reason = "未启用风雪规则版本"
		}
		if ready {
			obs, err := repo.Observations.LatestForLine(ctx, w.Deps.DB, win.LineID, false)
			if err != nil || now.Sub(obs.ObservedAt) > w.Deps.Cfg.ObsMaxGap {
				ready = false
				reason = "缺少连续有效的气象观测锚点"
			}
		}
		if ready {
			continue
		}
		if err := w.emitAlert(ctx, win.LineID, "window.near_start", domain.AlertWarn,
			fmt.Sprintf("运营窗口 %s 计划开始时间 %s 临近，但%s，存在无法按期开窗风险",
				win.ID, win.PlannedStart.Format(time.RFC3339), reason), now); err != nil {
			return err
		}
	}
	return nil
}

// closePastEnd 自动关闭超过计划结束时间的运营中窗口，关窗逻辑复用窗口服务的连续性校验。
func (w *Workers) closePastEnd(ctx context.Context, now time.Time) error {
	wins, err := repo.Windows.OpenPastEnd(ctx, w.Deps.DB, now)
	if err != nil {
		return err
	}
	for _, win := range wins {
		if _, err := w.Svc.Window.CloseWindow(ctx, "job:window.expiry", win.ID, win.Version,
			"超过计划结束时间自动关闭"); err != nil {
			return fmt.Errorf("自动关闭窗口 %s 失败: %w", win.ID, err)
		}
		w.Log.Info("运营窗口自动关闭", "window", win.ID, "line", win.LineID)
	}
	return nil
}

// cancelPastEnd 自动取消超过计划结束时间仍未开窗的计划窗口。
func (w *Workers) cancelPastEnd(ctx context.Context, now time.Time) error {
	wins, err := repo.Windows.PlannedPastEnd(ctx, w.Deps.DB, now)
	if err != nil {
		return err
	}
	for _, win := range wins {
		if err := sqlite.WithTx(ctx, w.Deps.DB, func(tx *sql.Tx) error {
			win.Status = domain.WindowCancelled
			win.CloseReason = "超过计划结束时间未开窗，自动取消"
			win.UpdatedAt = now
			n, err := repo.Windows.UpdateStatus(ctx, tx, win, win.Version)
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("窗口 %s 状态已被并发修改", win.ID)
			}
			return nil
		}); err != nil {
			return err
		}
		w.Log.Info("计划窗口自动取消", "window", win.ID, "line", win.LineID)
	}
	return nil
}

package jobs

import (
	"context"
	"fmt"
	"time"

	"sudao/internal/domain"
	"sudao/internal/repo"
)

// WeatherScan 极端天气扫描：
//  1. 对每条运营中线路，按启用规则评估最新非迟到观测：
//     达到停运阈值时自动下达停运命令（幂等键含观测 id，天然去重），
//     达到预警阈值时生成预警记录（按去重窗口抑制重复预警）；
//  2. 对运营中窗口，最新观测间隔超过连续性上限时自动下达停运命令。
func (w *Workers) WeatherScan(ctx context.Context) error {
	lines, err := repo.Lines.ListActive(ctx, w.Deps.DB)
	if err != nil {
		return err
	}
	now := w.Deps.Clock.Now()
	for _, line := range lines {
		if err := w.scanLine(ctx, line, now); err != nil {
			return err
		}
	}
	return nil
}

// scanLine 扫描单条线路的气象风险。
func (w *Workers) scanLine(ctx context.Context, line domain.Line, now time.Time) error {
	rule, err := repo.Rules.EnabledForLine(ctx, w.Deps.DB, line.ID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil
		}
		return err
	}
	obs, err := repo.Observations.LatestForLine(ctx, w.Deps.DB, line.ID, false)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil
		}
		return err
	}
	level := domain.EvaluateObservation(rule, obs)
	switch level {
	case domain.LevelStop:
		key := fmt.Sprintf("auto:stop:%s:%s", line.ID, obs.ID)
		if _, err := w.Svc.Shutdown.IssueCommand(ctx, "job:weather.scan", line.ID, key,
			fmt.Sprintf("极端天气自动停运：风速 %.1f m/s、能见度 %.0f m、积雪 %.1f cm",
				obs.WindMs, obs.VisibilityM, obs.SnowfallCm)); err != nil {
			return err
		}
	case domain.LevelWarn:
		if err := w.emitAlert(ctx, line.ID, "weather.warn", domain.AlertWarn,
			fmt.Sprintf("风雪预警：风速 %.1f m/s、能见度 %.0f m、积雪 %.1f cm",
				obs.WindMs, obs.VisibilityM, obs.SnowfallCm), now); err != nil {
			return err
		}
	}
	// 运营中窗口的气象连续性检查：超过最大间隔即自动停运。
	win, err := repo.Windows.OpenForLine(ctx, w.Deps.DB, line.ID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil
		}
		return err
	}
	if now.Sub(obs.ObservedAt) > w.Deps.Cfg.ObsMaxGap {
		key := fmt.Sprintf("auto:gap:%s:%s", line.ID, win.ID)
		_, err := w.Svc.Shutdown.IssueCommand(ctx, "job:weather.scan", line.ID, key,
			"运营窗口内气象观测中断，自动停运")
		return err
	}
	return nil
}

// emitAlert 在去重窗口内不重复的情况下写入预警。
func (w *Workers) emitAlert(ctx context.Context, lineID, kind string, level domain.AlertLevel, message string, now time.Time) error {
	exists, err := repo.Alerts.RecentExists(ctx, w.Deps.DB, lineID, kind, now.Add(-w.Deps.Cfg.AlertDedupe))
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return repo.Alerts.Insert(ctx, w.Deps.DB, domain.Alert{
		ID: domain.NewID("alr", now), LineID: lineID, Kind: kind,
		Level: level, Message: message, CreatedAt: now,
	})
}

// Package jobs 实现可重启恢复的后台作业：
// 极端天气扫描、检修超时、运营窗口临期、许可到期与失败作业重试。
// 每次执行持久化为 job_runs 记录，服务重启后自动恢复中断执行并按退避重试。
package jobs

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"sudao/internal/clock"
	"sudao/internal/config"
	"sudao/internal/domain"
	"sudao/internal/repo"
)

// 作业种类常量。
const (
	KindWeatherScan        = "weather.scan"        // 极端天气扫描
	KindMaintenanceTimeout = "maintenance.timeout" // 检修超时
	KindWindowExpiry       = "window.expiry"       // 运营窗口临期
	KindPermitExpiry       = "permit.expiry"       // 许可到期
	KindRetry              = "job.retry"           // 失败作业重试
)

// Handler 为作业执行函数。
type Handler func(ctx context.Context) error

// Scheduler 为后台作业调度器。
// 周期作业按间隔入队执行；执行记录持久化，失败按线性退避重试；
// 启动时将遗留“执行中”记录恢复为“待执行”，实现崩溃后的重启恢复。
type Scheduler struct {
	db       *sql.DB
	clock    clock.Clock
	cfg      config.Config
	log      *slog.Logger
	mu       sync.Mutex
	handlers map[string]Handler
	periodic map[string]time.Duration
	lastRun  map[string]time.Time
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewScheduler 创建调度器。
func NewScheduler(db *sql.DB, c clock.Clock, cfg config.Config, log *slog.Logger) *Scheduler {
	return &Scheduler{
		db: db, clock: c, cfg: cfg, log: log,
		handlers: map[string]Handler{},
		periodic: map[string]time.Duration{},
		lastRun:  map[string]time.Time{},
	}
}

// Register 注册作业：kind 唯一，interval 为周期执行间隔（0 表示仅手动/重试触发）。
func (s *Scheduler) Register(kind string, h Handler, interval time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[kind] = h
	if interval > 0 {
		s.periodic[kind] = interval
	}
}

// Recover 服务启动时恢复中断的作业执行记录。
func (s *Scheduler) Recover(ctx context.Context) (int64, error) {
	return repo.Jobs.RecoverInterrupted(ctx, s.db, s.clock.Now())
}

// Start 启动调度循环，直到 ctx 取消；返回前等待在跑执行结束。
func (s *Scheduler) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(s.cfg.JobInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.Tick(ctx); err != nil {
					s.log.Error("作业调度周期执行失败", "error", err.Error())
				}
			}
		}
	}()
}

// Stop 停止调度循环并等待退出。
func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

// Tick 执行一个调度周期：到期的周期作业入队执行，随后处理所有可执行记录。
// 该方法同步执行，测试可用手动时钟精确驱动。
func (s *Scheduler) Tick(ctx context.Context) error {
	now := s.clock.Now()
	s.mu.Lock()
	due := []string{}
	for kind, interval := range s.periodic {
		last, ok := s.lastRun[kind]
		if !ok || now.Sub(last) >= interval {
			due = append(due, kind)
			s.lastRun[kind] = now
		}
	}
	s.mu.Unlock()
	for _, kind := range due {
		if err := s.Enqueue(ctx, kind); err != nil {
			return err
		}
	}
	return s.ProcessDue(ctx, 50)
}

// Enqueue 为指定作业创建一条待执行记录。
func (s *Scheduler) Enqueue(ctx context.Context, kind string) error {
	now := s.clock.Now()
	return repo.Jobs.Insert(ctx, s.db, domain.JobRun{
		ID: domain.NewID("job", now), Kind: kind, Status: domain.JobPending,
		MaxAttempts: s.cfg.JobMaxAttempts, RunAfter: now, CreatedAt: now, UpdatedAt: now,
	})
}

// ProcessDue 执行所有到期的作业记录（含失败且到达重试时间的记录）。
func (s *Scheduler) ProcessDue(ctx context.Context, limit int) error {
	due, err := repo.Jobs.PickDue(ctx, s.db, s.clock.Now(), limit)
	if err != nil {
		return err
	}
	for _, run := range due {
		s.execute(ctx, run)
	}
	return nil
}

// execute 执行单条作业记录并落库结果；handler panic 视为执行失败。
func (s *Scheduler) execute(ctx context.Context, run domain.JobRun) {
	s.mu.Lock()
	h, ok := s.handlers[run.Kind]
	s.mu.Unlock()
	if !ok {
		_ = repo.Jobs.MarkFailed(ctx, s.db, run.ID, "未注册的作业种类: "+run.Kind,
			s.clock.Now().Add(s.backoff(run.Attempts+1)), s.clock.Now())
		return
	}
	if err := repo.Jobs.MarkRunning(ctx, s.db, run.ID, s.clock.Now()); err != nil {
		s.log.Error("作业标记执行中失败", "job", run.ID, "error", err.Error())
		return
	}
	err := runSafely(ctx, h)
	if err == nil {
		if err := repo.Jobs.MarkDone(ctx, s.db, run.ID, s.clock.Now()); err != nil {
			s.log.Error("作业标记完成失败", "job", run.ID, "error", err.Error())
		}
		s.log.Info("作业执行成功", "job", run.ID, "kind", run.Kind, "attempts", run.Attempts+1)
		return
	}
	next := s.clock.Now().Add(s.backoff(run.Attempts + 1))
	if merr := repo.Jobs.MarkFailed(ctx, s.db, run.ID, err.Error(), next, s.clock.Now()); merr != nil {
		s.log.Error("作业标记失败失败", "job", run.ID, "error", merr.Error())
	}
	s.log.Warn("作业执行失败，等待重试", "job", run.ID, "kind", run.Kind,
		"attempts", run.Attempts+1, "next_run_after", next, "error", err.Error())
}

// backoff 计算第 attempts 次执行后的线性退避时长。
func (s *Scheduler) backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	return time.Duration(attempts) * s.cfg.JobRetryBackoff
}

// runSafely 捕获 handler panic 并转为错误。
func runSafely(ctx context.Context, h Handler) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = errPanic{v: p}
		}
	}()
	return h(ctx)
}

// errPanic 为 panic 转换的错误。
type errPanic struct{ v any }

// Error 实现 error 接口。
func (e errPanic) Error() string { return "作业执行 panic" }

// Requeue 手工重试一条失败作业记录。
func (s *Scheduler) Requeue(ctx context.Context, id string) (bool, error) {
	n, err := repo.Jobs.Requeue(ctx, s.db, id, s.clock.Now())
	return n > 0, err
}

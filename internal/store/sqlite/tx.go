package sqlite

import (
	"context"
	"database/sql"
	"fmt"
)

// Querier 抽象 *sql.DB 与 *sql.Tx 的共同接口，
// 使仓储方法既能独立执行，也能参与真实事务并在出错时整体回滚。
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// WithTx 在真实 SQLite 事务中执行 fn：fn 返回错误（或发生 panic）时完整回滚，
// 否则提交。停运封锁与工单启用、巡检封存与异常生成、载荷试验与复开许可
// 等复合写入均通过该函数保证原子性。
func WithTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("提交事务失败: %w", err)
	}
	return nil
}

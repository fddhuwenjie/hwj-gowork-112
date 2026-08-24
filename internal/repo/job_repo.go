package repo

import (
	"context"
	"time"

	"sudao/internal/domain"
	"sudao/internal/store/sqlite"
)

// JobRepo 为后台作业执行记录仓储。
// 记录持久化到 SQLite，服务重启后可恢复中断的执行并继续失败重试。
type JobRepo struct{}

const jobColumns = `id, kind, status, attempts, max_attempts, last_error, run_after, created_at, updated_at`

// scanJob 扫描一行作业记录。
func scanJob(row interface{ Scan(...any) error }) (domain.JobRun, error) {
	var j domain.JobRun
	var runAfter, created, updated string
	err := row.Scan(&j.ID, &j.Kind, &j.Status, &j.Attempts, &j.MaxAttempts,
		&j.LastError, &runAfter, &created, &updated)
	if err != nil {
		return j, err
	}
	if j.RunAfter, err = parseTime(runAfter); err != nil {
		return j, err
	}
	if j.CreatedAt, err = parseTime(created); err != nil {
		return j, err
	}
	j.UpdatedAt, err = parseTime(updated)
	return j, err
}

// Insert 插入作业执行记录。
func (JobRepo) Insert(ctx context.Context, q sqlite.Querier, j domain.JobRun) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO job_runs(`+jobColumns+`) VALUES(?,?,?,?,?,?,?,?,?)`,
		j.ID, j.Kind, string(j.Status), j.Attempts, j.MaxAttempts,
		j.LastError, fmtTime(j.RunAfter), fmtTime(j.CreatedAt), fmtTime(j.UpdatedAt))
	return err
}

// Get 按 id 查询作业记录。
func (JobRepo) Get(ctx context.Context, q sqlite.Querier, id string) (domain.JobRun, error) {
	return scanJob(q.QueryRowContext(ctx,
		`SELECT `+jobColumns+` FROM job_runs WHERE id=?`, id))
}

// MarkRunning 将作业置为执行中并累加尝试次数。
func (JobRepo) MarkRunning(ctx context.Context, q sqlite.Querier, id string, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`UPDATE job_runs SET status=?, attempts=attempts+1, updated_at=? WHERE id=?`,
		string(domain.JobRunning), fmtTime(now), id)
	return err
}

// MarkDone 将作业置为成功。
func (JobRepo) MarkDone(ctx context.Context, q sqlite.Querier, id string, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`UPDATE job_runs SET status=?, last_error='', updated_at=? WHERE id=?`,
		string(domain.JobDone), fmtTime(now), id)
	return err
}

// MarkFailed 将作业置为失败并设置下次可重试时间。
func (JobRepo) MarkFailed(ctx context.Context, q sqlite.Querier, id, errMsg string, nextRun time.Time, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`UPDATE job_runs SET status=?, last_error=?, run_after=?, updated_at=? WHERE id=?`,
		string(domain.JobFailed), errMsg, fmtTime(nextRun), fmtTime(now), id)
	return err
}

// RecoverInterrupted 服务启动时将遗留“执行中”记录恢复为“待执行”，实现重启恢复。
func (JobRepo) RecoverInterrupted(ctx context.Context, q sqlite.Querier, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE job_runs SET status=?, updated_at=? WHERE status=?`,
		string(domain.JobPending), fmtTime(now), string(domain.JobRunning))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PickDue 选出当前可执行的作业：待执行，或失败且到达重试时间且未超最大次数。
func (JobRepo) PickDue(ctx context.Context, q sqlite.Querier, now time.Time, limit int) ([]domain.JobRun, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM job_runs
		 WHERE (status=? AND run_after<=?) OR (status=? AND run_after<=? AND attempts<max_attempts)
		 ORDER BY run_after, id LIMIT ?`,
		string(domain.JobPending), fmtTime(now),
		string(domain.JobFailed), fmtTime(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.JobRun{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, j)
	}
	return items, rows.Err()
}

// Requeue 手工重试：将失败作业重新置为待执行。
func (JobRepo) Requeue(ctx context.Context, q sqlite.Querier, id string, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE job_runs SET status=?, run_after=?, updated_at=? WHERE id=? AND status=?`,
		string(domain.JobPending), fmtTime(now), fmtTime(now), id, string(domain.JobFailed))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListPage 按 id 游标稳定分页列出作业记录，可按状态过滤。
func (JobRepo) ListPage(ctx context.Context, q sqlite.Querier, cursor string, limit int, status string) (Page[domain.JobRun], error) {
	query := `SELECT ` + jobColumns + ` FROM job_runs WHERE id > ?`
	args := []any{cursor}
	if status != "" {
		query += ` AND status=?`
		args = append(args, status)
	}
	query += ` ORDER BY id LIMIT ?`
	args = append(args, limit+1)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return Page[domain.JobRun]{}, err
	}
	defer rows.Close()
	items := []domain.JobRun{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return Page[domain.JobRun]{}, err
		}
		items = append(items, j)
	}
	if err := rows.Err(); err != nil {
		return Page[domain.JobRun]{}, err
	}
	return trimPage(items, limit, func(j domain.JobRun) string { return j.ID }), nil
}

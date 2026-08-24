package service

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/audit"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// ShutdownService 负责停运命令与停运封锁。
// 命令执行在真实事务内完成：命令落库、封锁建立、运营中窗口异常关闭、
// 隔离工单启用，任何一步失败即整体回滚。
type ShutdownService struct {
	deps Deps
}

// IssueResult 为停运命令执行结果。
type IssueResult struct {
	Command   domain.ShutdownCommand `json:"command"`
	Lockout   domain.Lockout         `json:"lockout"`
	WorkOrder domain.WorkOrder       `json:"work_order"`
	// Replayed 为 true 表示命中幂等键，返回的是首次执行的结果。
	Replayed bool `json:"replayed"`
}

// IssueCommand 执行停运命令（幂等键去重）。
// 重复提交相同 idempotency_key 时直接返回首次结果，不重复执行封锁动作。
func (s *ShutdownService) IssueCommand(ctx context.Context, actor, lineID, key, reason string) (*IssueResult, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, apperr.Validation("停运命令必须携带幂等键 idempotency_key")
	}
	if strings.TrimSpace(reason) == "" {
		return nil, apperr.Validation("停运原因不能为空")
	}
	if existing, err := repo.Shutdowns.CommandByKey(ctx, s.deps.DB, key); err == nil {
		if existing.LineID != lineID {
			return nil, apperr.IdemConflict(key)
		}
		return s.replayResult(ctx, existing)
	} else if !repo.IsNoRows(err) {
		return nil, apperr.Internal(err)
	}
	now := s.deps.Clock.Now()
	cmd := domain.ShutdownCommand{
		ID: domain.NewID("cmd", now), LineID: lineID,
		IdempotencyKey: key, Reason: reason, CreatedAt: now,
	}
	lockout := domain.Lockout{
		ID: domain.NewID("lck", now), LineID: lineID,
		CommandID: cmd.ID, Active: true, CreatedAt: now,
	}
	var order domain.WorkOrder
	rec := audit.NewRecorder(s.deps.Clock, actor)
	err := sqlite.WithTx(ctx, s.deps.DB, func(tx *sql.Tx) error {
		line, err := mustLine(ctx, tx, lineID)
		if err != nil {
			return err
		}
		if err := repo.Shutdowns.InsertCommand(ctx, tx, cmd); err != nil {
			return apperr.Internal(err)
		}
		if err := repo.Shutdowns.InsertLockout(ctx, tx, lockout); err != nil {
			return apperr.Internal(err)
		}
		// 若存在运营中窗口则异常关闭，并标记线路必须关联复检。
		if w, err := repo.Windows.OpenForLine(ctx, tx, lineID); err == nil {
			w.Status = domain.WindowAbnormalClosed
			w.CloseReason = "停运命令触发紧急关闭: " + reason
			w.ClosedAt = &now
			w.UpdatedAt = now
			if _, err := repo.Windows.UpdateStatus(ctx, tx, w, w.Version); err != nil {
				return apperr.Internal(err)
			}
			if err := repo.Lines.SetRecheckRequired(ctx, tx, lineID, true, now); err != nil {
				return apperr.Internal(err)
			}
		} else if !repo.IsNoRows(err) {
			return apperr.Internal(err)
		}
		// 同事务启用封锁隔离工单，覆盖线路全部支架区段。
		sections, err := repo.Sections.ListByLine(ctx, tx, lineID)
		if err != nil {
			return apperr.Internal(err)
		}
		sectionIDs := make([]string, 0, len(sections))
		for _, sec := range sections {
			sectionIDs = append(sectionIDs, sec.ID)
		}
		order = domain.WorkOrder{
			ID: domain.NewID("wo", now), LineID: lineID, LockoutID: lockout.ID,
			Title: "停运封锁隔离检查（" + line.Name + "）", SectionIDs: sectionIDs,
			Crew: "封锁值班组", Status: domain.OrderIsolated,
			DeadlineAt: now.Add(24 * time.Hour),
			Version:    1, CreatedAt: now, UpdatedAt: now,
		}
		if err := repo.WorkOrders.Insert(ctx, tx, order); err != nil {
			return apperr.Internal(err)
		}
		if err := rec.Record(ctx, tx, "shutdown_command", cmd.ID, "issue", map[string]any{
			"line_id": lineID, "reason": reason,
		}); err != nil {
			return err
		}
		return rec.Record(ctx, tx, "lockout", lockout.ID, "activate", map[string]any{
			"work_order_id": order.ID,
		})
	})
	if err != nil {
		return nil, err
	}
	return &IssueResult{Command: cmd, Lockout: lockout, WorkOrder: order}, nil
}

// replayResult 按首次执行结果组装幂等重放响应。
func (s *ShutdownService) replayResult(ctx context.Context, cmd domain.ShutdownCommand) (*IssueResult, error) {
	var lockout domain.Lockout
	page, err := repo.Shutdowns.ListLockouts(ctx, s.deps.DB, cmd.LineID, "", 100)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	for _, l := range page.Items {
		if l.CommandID == cmd.ID {
			lockout = l
			break
		}
	}
	return &IssueResult{Command: cmd, Lockout: lockout, Replayed: true}, nil
}

// ReleaseLockout 解除停运封锁。
// 封锁为一次性终态转换：active=true → 已解除，解除后即不可再解除。
// 网络重试导致同一解除请求再次到达时，明确返回 STATE_CONFLICT 并保留原有解除记录，
// 避免值班人员误以为重复操作仍然有效。
func (s *ShutdownService) ReleaseLockout(ctx context.Context, actor, lockoutID string) (*domain.Lockout, error) {
	lockout, err := repo.Shutdowns.GetLockout(ctx, s.deps.DB, lockoutID)
	if err != nil {
		if repo.IsNoRows(err) {
			return nil, apperr.NotFoundf("封锁 %s 不存在", lockoutID)
		}
		return nil, apperr.Internal(err)
	}
	if !lockout.Active {
		// 封锁已解除（active=false 即终态），重复解除视为状态冲突，
		// 携带原有解除时刻供客户端核对，保留首次解除记录不变。
		conflict := apperr.StateConflict("封锁已解除，禁止重复解除").
			With("lockout_id", lockout.ID).
			With("released_at", fmtReleasedAt(lockout.ReleasedAt))
		return nil, conflict
	}
	now := s.deps.Clock.Now()
	n, err := repo.Shutdowns.ReleaseLockout(ctx, s.deps.DB, lockoutID, now)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if n == 0 {
		// 并发解除：读取后另一请求已先解除。按已解除终态冲突处理，不覆盖既有记录。
		updated, gerr := repo.Shutdowns.GetLockout(ctx, s.deps.DB, lockoutID)
		if gerr != nil {
			return nil, apperr.Internal(gerr)
		}
		conflict := apperr.StateConflict("封锁已解除，禁止重复解除").
			With("lockout_id", updated.ID).
			With("released_at", fmtReleasedAt(updated.ReleasedAt))
		return nil, conflict
	}
	rec := audit.NewRecorder(s.deps.Clock, actor)
	if err := rec.Record(ctx, s.deps.DB, "lockout", lockoutID, "release", nil); err != nil {
		return nil, apperr.Internal(err)
	}
	updated, err := repo.Shutdowns.GetLockout(ctx, s.deps.DB, lockoutID)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return &updated, nil
}

// fmtReleasedAt 将解除时刻格式化为 RFC3339Nano 文本，供错误细节回传客户端核对；
// nil（理论上不应出现于已解除封锁）时返回空串。
func fmtReleasedAt(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// ListCommands 稳定分页查询线路停运命令。
func (s *ShutdownService) ListCommands(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.ShutdownCommand], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.ShutdownCommand]{}, err
	}
	page, err := repo.Shutdowns.ListCommands(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// ListLockouts 稳定分页查询线路封锁。
func (s *ShutdownService) ListLockouts(ctx context.Context, lineID, cursor string, limit int) (repo.Page[domain.Lockout], error) {
	if _, err := mustLine(ctx, s.deps.DB, lineID); err != nil {
		return repo.Page[domain.Lockout]{}, err
	}
	page, err := repo.Shutdowns.ListLockouts(ctx, s.deps.DB, lineID, cursor, limit)
	if err != nil {
		return page, apperr.Internal(err)
	}
	return page, nil
}

// Package audit 提供审计事件写入能力。
// 审计写入与业务写入处于同一 SQLite 事务，业务回滚时审计随之回滚。
package audit

import (
	"context"
	"encoding/json"

	"sudao/internal/clock"
	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/store/sqlite"
)

// Recorder 记录审计事件。
type Recorder struct {
	Clock clock.Clock
	Actor string
}

// NewRecorder 创建审计记录器，actor 为空时使用 system。
func NewRecorder(c clock.Clock, actor string) Recorder {
	if actor == "" {
		actor = "system"
	}
	return Recorder{Clock: c, Actor: actor}
}

// Record 在事务 q 内写入一条审计事件，payload 会被序列化为 JSON。
func (r Recorder) Record(ctx context.Context, q sqlite.Querier, entity, entityID, action string, payload any) error {
	now := r.Clock.Now()
	body := "{}"
	if payload != nil {
		if b, err := json.Marshal(payload); err == nil {
			body = string(b)
		}
	}
	return repo.Audits.Insert(ctx, q, domain.AuditEvent{
		ID:        domain.NewID("aud", now),
		Entity:    entity,
		EntityID:  entityID,
		Action:    action,
		Actor:     r.Actor,
		Payload:   body,
		CreatedAt: now,
	})
}

package service

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/store"
)

func auditAction(ctx context.Context, db *store.Store, actorType, actorID, action, targetType, targetID, result string) {
	db.QueueAudit(ctx, store.AuditEvent{
		ActorType: actorType, ActorID: actorID, Action: action,
		TargetType: targetType, TargetID: targetID,
		Details: map[string]any{"phase": "result", "result": result},
	})
}

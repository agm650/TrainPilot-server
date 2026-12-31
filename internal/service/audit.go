package service

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/persistence"
)

func auditAction(ctx context.Context, db AuditRepository, actorType, actorID, action, targetType, targetID, result string) {
	db.QueueAudit(ctx, persistence.AuditEvent{
		ActorType: actorType, ActorID: actorID, Action: action,
		TargetType: targetType, TargetID: targetID,
		Details: map[string]any{"phase": "result", "result": result},
	})
}

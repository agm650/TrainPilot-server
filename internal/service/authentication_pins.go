package service

import (
	"context"

	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func (a *AuthService) SessionReferences() *coordination.SessionReferences { return a.sessionReferences }

// AuthenticatePinned admits a request atomically with respect to session purge.
// The caller releases its pin after all work, including WebSocket disconnect
// hooks, has completed. Ordinary Authenticate remains a side-effect-free lookup
// apart from its existing activity/audit writes.
func (a *AuthService) AuthenticatePinned(ctx context.Context, token string) (model.User, model.Session, func(), error) {
	done, err := a.sessionReferences.BeginAuthentication(ctx)
	if err != nil {
		return model.User{}, model.Session{}, nil, err
	}
	defer done()
	user, session, err := a.Authenticate(ctx, token)
	if err != nil {
		return user, session, nil, err
	}
	return user, session, a.sessionReferences.Pin(session.ID), nil
}

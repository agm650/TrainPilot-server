package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/coordination"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
)

var ErrStorageUnavailable = errors.New("required persistent state is unavailable")

type TokenPair struct {
	AccessToken      string     `json:"accessToken"`
	RefreshToken     string     `json:"refreshToken"`
	AccessExpiresAt  time.Time  `json:"accessExpiresAt"`
	RefreshExpiresAt time.Time  `json:"refreshExpiresAt"`
	SessionID        string     `json:"sessionId"`
	User             model.User `json:"user"`
}
type AuthService struct {
	metrics               *observability.Metrics
	logger                *slog.Logger
	store                 AuthenticationRepository
	users                 *UserService
	clock                 clock.Clock
	accessTTL, refreshTTL time.Duration
	loginLimiter          *loginLimiter
	sessionReferences     *coordination.SessionReferences
}

func NewAuthService(s AuthenticationRepository, u *UserService, c clock.Clock, access, refresh time.Duration) *AuthService {
	return &AuthService{store: s, users: u, clock: c, accessTTL: access, refreshTTL: refresh, loginLimiter: newLoginLimiter(auth.DefaultLoginPolicy(), c), sessionReferences: coordination.NewSessionReferences()}
}
func (a *AuthService) SetMetrics(metrics *observability.Metrics) { a.metrics = metrics }
func (a *AuthService) SetLogger(logger *slog.Logger)             { a.logger = logger }
func (a *AuthService) Login(ctx context.Context, username, password, clientID, clientName, platform string) (pair TokenPair, err error) {
	ctx, finishLog := observability.BeginOperation(ctx, a.logger, "auth", "login")
	defer func() { finishLog(authLogResult(err)) }()
	defer func() { a.metrics.ObserveAuth("login", authLogResult(err)) }()
	defer func() {
		auditAction(ctx, a.store, "user", pair.User.ID, "auth.login", "account", pair.User.ID, authLogResult(err))
	}()
	finishCheck, err := a.loginLimiter.begin(ctx, username)
	if err != nil {
		return TokenPair{}, err
	}
	user, err := a.users.verifyCredentials(ctx, username, password)
	finishCheck(err)
	if err != nil {
		return TokenPair{}, err
	}
	return a.newSession(ctx, user, clientID, clientName, platform)
}
func (a *AuthService) newSession(ctx context.Context, verified persistence.UserAuth, clientID, clientName, platform string) (TokenPair, error) {
	user := verified.User
	at, ah, err := auth.NewToken()
	if err != nil {
		return TokenPair{}, err
	}
	rt, rh, err := auth.NewToken()
	if err != nil {
		return TokenPair{}, err
	}
	now := a.clock.Now()
	sess := model.Session{ID: newID(), UserID: user.ID, ClientID: clientID, ClientName: clientName, Platform: platform, AccessHash: ah, RefreshHash: rh, AccessExpiry: now.Add(a.accessTTL), RefreshExpiry: now.Add(a.refreshTTL), CreatedAt: now, LastSeenAt: now}
	if err := a.store.CreateVerifiedSession(ctx, sess, verified.PasswordHash); err != nil {
		return TokenPair{}, err
	}
	_ = a.store.UpdateLastLogin(ctx, user.ID, now)
	return TokenPair{AccessToken: at, RefreshToken: rt, AccessExpiresAt: sess.AccessExpiry, RefreshExpiresAt: sess.RefreshExpiry, SessionID: sess.ID, User: user}, nil
}
func (a *AuthService) Authenticate(ctx context.Context, token string) (user model.User, session model.Session, err error) {
	defer func() { a.metrics.ObserveAuth("authenticate", authLogResult(err)) }()
	started := time.Now()
	defer func() {
		if err != nil {
			auditAction(ctx, a.store, "unknown", "", "auth.authenticate", "account", "", authLogResult(err))
			observability.LogOperation(ctx, a.logger, "auth", "authenticate", "result", authLogResult(err), time.Since(started))
		}
	}()
	if token == "" {
		return model.User{}, model.Session{}, ErrInvalidAccessToken
	}
	sess, err := a.store.SessionByAccessHash(ctx, auth.HashToken(token))
	if err != nil && !errors.Is(err, faults.ErrNotFound) {
		return model.User{}, model.Session{}, ErrStorageUnavailable
	}
	if err != nil {
		return model.User{}, model.Session{}, ErrInvalidAccessToken
	}
	now := a.clock.Now()
	if sess.RevokedAt != nil {
		return model.User{}, model.Session{}, ErrInvalidAccessToken
	}
	if !now.Before(sess.AccessExpiry) {
		return model.User{}, model.Session{}, ErrAccessTokenExpired
	}
	found, err := a.store.GetUserByID(ctx, sess.UserID)
	if err != nil && !errors.Is(err, faults.ErrNotFound) {
		return model.User{}, model.Session{}, ErrStorageUnavailable
	}
	if err != nil || !found.User.Enabled {
		return model.User{}, model.Session{}, ErrInvalidAccessToken
	}
	if now.Sub(sess.LastSeenAt) >= persistence.SessionTouchInterval {
		_ = a.store.TouchSession(ctx, sess.ID, now)
	}
	return found.User, sess, nil
}
func (a *AuthService) Refresh(ctx context.Context, token string) (pair TokenPair, err error) {
	ctx, finishLog := observability.BeginOperation(ctx, a.logger, "auth", "refresh")
	defer func() { finishLog(authLogResult(err)) }()
	defer func() { a.metrics.ObserveAuth("refresh", authLogResult(err)) }()
	defer func() {
		auditAction(ctx, a.store, "user", pair.User.ID, "auth.refresh", "account", pair.User.ID, authLogResult(err))
	}()
	sess, err := a.store.SessionByRefreshHash(ctx, auth.HashToken(token))
	if err != nil {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	now := a.clock.Now()
	if sess.RevokedAt != nil {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	if !now.Before(sess.RefreshExpiry) {
		return TokenPair{}, ErrRefreshTokenExpired
	}
	found, err := a.store.GetUserByID(ctx, sess.UserID)
	if err != nil || !found.User.Enabled {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	at, ah, err := auth.NewToken()
	if err != nil {
		return TokenPair{}, err
	}
	rt, rh, err := auth.NewToken()
	if err != nil {
		return TokenPair{}, err
	}
	accessExp := now.Add(a.accessTTL)
	refreshExp := now.Add(a.refreshTTL)
	if err := a.store.RotateSessionTokens(ctx, sess, ah, rh, accessExp, refreshExp, a.clock.Now); err != nil {
		if errors.Is(err, faults.ErrNotFound) {
			return TokenPair{}, ErrInvalidRefreshToken
		}
		if errors.Is(err, faults.ErrSessionExpired) {
			return TokenPair{}, ErrRefreshTokenExpired
		}
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: at, RefreshToken: rt, AccessExpiresAt: accessExp, RefreshExpiresAt: refreshExp, SessionID: sess.ID, User: found.User}, nil
}
func (a *AuthService) Logout(ctx context.Context, sessionID string) (err error) {
	ctx, finishLog := observability.BeginOperation(ctx, a.logger, "auth", "logout")
	defer func() { finishLog(authLogResult(err)) }()
	defer func() { a.metrics.ObserveAuth("logout", authLogResult(err)) }()
	defer func() {
		auditAction(ctx, a.store, "session", sessionID, "auth.logout", "session", sessionID, authLogResult(err))
	}()
	return a.store.RevokeSession(ctx, sessionID, a.clock.Now())
}

func authLogResult(err error) string {
	switch {
	case errors.Is(err, ErrLoginRateLimited):
		return "rate_limited"
	case errors.Is(err, ErrInvalidAccessToken):
		return "invalid_access_token"
	case errors.Is(err, ErrAccessTokenExpired):
		return "access_token_expired"
	case errors.Is(err, ErrInvalidRefreshToken):
		return "invalid_refresh_token"
	case errors.Is(err, ErrRefreshTokenExpired):
		return "refresh_token_expired"
	case errors.Is(err, ErrStorageUnavailable):
		return "storage_unavailable"
	default:
		return metricResult(err)
	}
}

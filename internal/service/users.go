package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,31}$`)

type UserService struct {
	store          UserRepository
	clock          clock.Clock
	passwordParams auth.PasswordParams
}

func NewUserService(s UserRepository, c clock.Clock) *UserService {
	return &UserService{store: s, clock: c, passwordParams: auth.DefaultPasswordParams()}
}
func NewUserServiceWithPasswordParams(s UserRepository, c clock.Clock, params auth.PasswordParams) *UserService {
	return &UserService{store: s, clock: c, passwordParams: params}
}
func (u *UserService) Create(ctx context.Context, username, display, password string, role model.Role, mustChange bool, bootstrap bool) (created model.User, err error) {
	defer func() {
		auditAction(ctx, u.store, "local_os", "", "user.create", "user", created.ID, metricResult(err))
	}()
	username = strings.TrimSpace(username)
	if !usernamePattern.MatchString(username) {
		return model.User{}, errors.New("username must be 3-32 characters and use letters, digits, dot, underscore or dash")
	}
	if !role.Valid() {
		return model.User{}, errors.New("invalid role")
	}
	if bootstrap {
		count, err := u.store.UserCount(ctx)
		if err != nil {
			return model.User{}, err
		}
		if count != 0 {
			return model.User{}, errors.New("bootstrap is only allowed when no user exists")
		}
	}
	hash, err := auth.HashPassword(password, u.passwordParams)
	if err != nil {
		return model.User{}, err
	}
	now := u.clock.Now()
	user := model.User{ID: newID(), Username: username, DisplayName: display, Role: role, Enabled: true, MustChangePassword: mustChange, CreatedAt: now, UpdatedAt: now}
	if bootstrap {
		err = u.store.CreateFirstUser(ctx, user, hash)
	} else {
		err = u.store.CreateUser(ctx, user, hash)
	}
	if err != nil {
		return model.User{}, err
	}
	return user, nil
}
func (u *UserService) List(ctx context.Context) ([]model.User, error) { return u.store.ListUsers(ctx) }
func (u *UserService) SetEnabled(ctx context.Context, username string, enabled bool) (err error) {
	action := "user.disable"
	if enabled {
		action = "user.enable"
	}
	defer func() { auditAction(ctx, u.store, "local_os", "", action, "user", username, metricResult(err)) }()
	return u.store.SetUserEnabled(ctx, username, enabled, u.clock.Now())
}
func (u *UserService) SetRole(ctx context.Context, username string, role model.Role) (err error) {
	defer func() { auditAction(ctx, u.store, "local_os", "", "user.role", "user", username, metricResult(err)) }()
	if !role.Valid() {
		return fmt.Errorf("invalid role")
	}
	return u.store.SetUserRole(ctx, username, role, u.clock.Now())
}
func (u *UserService) SetPassword(ctx context.Context, username, password string, mustChange bool) (err error) {
	defer func() {
		auditAction(ctx, u.store, "local_os", "", "user.password", "user", username, metricResult(err))
	}()
	hash, err := auth.HashPassword(password, u.passwordParams)
	if err != nil {
		return err
	}
	return u.store.SetPassword(ctx, username, hash, mustChange, u.clock.Now())
}
func (u *UserService) Verify(ctx context.Context, username, password string) (model.User, error) {
	found, err := u.verifyCredentials(ctx, username, password)
	return found.User, err
}

func (u *UserService) verifyCredentials(ctx context.Context, username, password string) (persistence.UserAuth, error) {
	found, err := u.store.GetUserByUsername(ctx, username)
	if err != nil {
		return persistence.UserAuth{}, err
	}
	if !found.User.Enabled {
		return persistence.UserAuth{}, errors.New("user disabled")
	}
	ok, err := auth.VerifyPassword(found.PasswordHash, password)
	if err != nil || !ok {
		return persistence.UserAuth{}, errors.New("invalid credentials")
	}
	return found, nil
}

var _ = time.Second

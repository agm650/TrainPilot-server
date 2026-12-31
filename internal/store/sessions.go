package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/persistence"
	"github.com/agm650/TrainPilot-server/internal/persistence/faults"
	"github.com/agm650/TrainPilot-server/internal/sqlite"
)

// SessionTouchInterval bounds the precision of last_seen_at. Authentication
// and revocation still use the current session row on every request.
const SessionTouchInterval = persistence.SessionTouchInterval

func (s *Store) CreateSession(ctx context.Context, sess model.Session) error {
	return s.insertSession(ctx, sess, nil)
}
func (s *Store) CreateVerifiedSession(ctx context.Context, sess model.Session, verifiedHash string) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "insert_verified_session", started, err) }()
	return s.insertSession(ctx, sess, &verifiedHash)
}
func (s *Store) insertSession(ctx context.Context, sess model.Session, verifiedHash *string) error {
	query := `INSERT INTO sessions(id,user_id,client_id,client_name,platform,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at,created_at,last_seen_at)
		SELECT ?,?,?,?,?,?,?,?,?,?,?`
	args := []any{sess.ID, sess.UserID, sess.ClientID, sess.ClientName, sess.Platform, sess.AccessHash, sess.RefreshHash,
		timeText(sess.AccessExpiry), timeText(sess.RefreshExpiry), timeText(sess.CreatedAt), timeText(sess.LastSeenAt)}
	if verifiedHash != nil {
		query += " WHERE EXISTS(SELECT 1 FROM users WHERE id=? AND enabled=1 AND password_hash=?)"
		args = append(args, sess.UserID, *verifiedHash)
	}
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err == nil {
		err = requireAffected(res)
	}
	return err
}

func scanSession(scanner interface{ Scan(...any) error }) (model.Session, error) {
	var sess model.Session
	var accessExp, refreshExp, created, seen string
	var revoked sql.NullString
	err := scanner.Scan(&sess.ID, &sess.UserID, &sess.ClientID, &sess.ClientName, &sess.Platform, &sess.AccessHash, &sess.RefreshHash, &accessExp, &refreshExp, &created, &seen, &revoked)
	if err != nil {
		return sess, err
	}
	var e error
	if sess.AccessExpiry, e = parseTime(accessExp); e != nil {
		return sess, e
	}
	if sess.RefreshExpiry, e = parseTime(refreshExp); e != nil {
		return sess, e
	}
	if sess.CreatedAt, e = parseTime(created); e != nil {
		return sess, e
	}
	if sess.LastSeenAt, e = parseTime(seen); e != nil {
		return sess, e
	}
	sess.RevokedAt, e = nullableTime(revoked)
	return sess, e
}

func (s *Store) SessionByAccessHash(ctx context.Context, hash string) (model.Session, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id,user_id,client_id,client_name,platform,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at,created_at,last_seen_at,revoked_at FROM sessions WHERE access_token_hash=?`, hash)
	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return sess, ErrNotFound
	}
	return sess, err
}

func (s *Store) SessionByID(ctx context.Context, id string) (session model.Session, err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "get_session", started, err) }()
	row := s.DB.QueryRowContext(ctx, `SELECT id,user_id,client_id,client_name,platform,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at,created_at,last_seen_at,revoked_at FROM sessions WHERE id=?`, id)
	session, err = scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return session, err
}

func (s *Store) SessionByRefreshHash(ctx context.Context, hash string) (model.Session, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id,user_id,client_id,client_name,platform,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at,created_at,last_seen_at,revoked_at FROM sessions WHERE refresh_token_hash=?`, hash)
	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return sess, ErrNotFound
	}
	return sess, err
}

var ErrSessionExpired = faults.ErrSessionExpired

// Sample the clock after acquiring the SQLite writer. A refresh waiting for
// another writer must still be valid when its rotation is admitted.
func (s *Store) RotateSessionTokens(ctx context.Context, expected model.Session, accessHash, refreshHash string, accessExp, refreshExp time.Time, now func() time.Time) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "rotate_session_tokens", started, err) }()
	return s.DB.WithTransaction(ctx, func(tx *sqlite.Tx) error {
		at := now()
		if !at.Before(expected.RefreshExpiry) {
			return ErrSessionExpired
		}
		res, err := tx.ExecContext(ctx, `UPDATE sessions SET access_token_hash=?,refresh_token_hash=?,access_expires_at=?,refresh_expires_at=?,last_seen_at=?
          WHERE id=? AND refresh_token_hash=? AND refresh_expires_at COLLATE trainpilot_instant=? AND revoked_at IS NULL
          AND EXISTS (SELECT 1 FROM users WHERE id=sessions.user_id AND enabled=1)`,
			accessHash, refreshHash, timeText(accessExp), timeText(refreshExp), timeText(at), expected.ID, expected.RefreshHash, timeText(expected.RefreshExpiry))
		if err != nil {
			return err
		}
		return requireAffected(res)
	})
}

func (s *Store) TouchSession(ctx context.Context, id string, now time.Time) (err error) {
	started := time.Now()
	defer func() { s.observe(ctx, "touch_session", started, err) }()
	_, err = s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at=? WHERE id=? AND revoked_at IS NULL AND last_seen_at COLLATE trainpilot_instant<=?`,
		timeText(now), id, timeText(now.Add(-SessionTouchInterval)))
	return err
}

func (s *Store) RevokeSession(ctx context.Context, id string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, timeText(now), id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) RevokeUserSessions(ctx context.Context, userID string, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE user_id=? AND revoked_at IS NULL`, timeText(now), userID)
	return err
}

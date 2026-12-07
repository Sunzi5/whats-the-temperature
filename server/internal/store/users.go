package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
)

var usernameRe = regexp.MustCompile(`^[a-z0-9_.-]{2,32}$`)

func ValidUsername(s string) bool { return usernameRe.MatchString(s) }

// ErrLastAdmin is returned when a change would leave no admin.
var ErrLastAdmin = errors.New("last admin")

type User struct {
	Username  string
	Admin     bool
	CreatedAt int64
}

func (s *Store) CreateUser(ctx context.Context, username, hash string, admin bool, now int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, admin, created_at) VALUES (?, ?, ?, ?)`, username, hash, admin, now)
	if isConstraint(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) PasswordHash(ctx context.Context, username string) (string, error) {
	var h string
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE username = ?`, username).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return h, err
}

func (s *Store) SetPasswordHash(ctx context.Context, username, hash string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE username = ?`, hash, username))
}

func (s *Store) IsAdmin(ctx context.Context, username string) (bool, error) {
	var a bool
	err := s.db.QueryRowContext(ctx, `SELECT admin FROM users WHERE username = ?`, username).Scan(&a)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return a, err
}

// notLastAdmin matches rows whose removal or demotion leaves at least one admin.
const notLastAdmin = ` AND (admin = 0 OR (SELECT COUNT(*) FROM users WHERE admin = 1) > 1)`

// SetAdmin grants or revokes admin rights. With keepAdmin set, revoking the
// last admin fails with ErrLastAdmin.
func (s *Store) SetAdmin(ctx context.Context, username string, admin, keepAdmin bool) error {
	q := `UPDATE users SET admin = ? WHERE username = ?`
	if !admin && keepAdmin {
		q += notLastAdmin
	}
	return s.lastAdminErr(ctx, username, affected(s.db.ExecContext(ctx, q, admin, username)))
}

// DeleteUser deletes a user and their sessions. With keepAdmin set, deleting
// the last admin fails with ErrLastAdmin.
func (s *Store) DeleteUser(ctx context.Context, username string, keepAdmin bool) error {
	q := `DELETE FROM users WHERE username = ?`
	if keepAdmin {
		q += notLastAdmin
	}
	return s.lastAdminErr(ctx, username, affected(s.db.ExecContext(ctx, q, username)))
}

func (s *Store) lastAdminErr(ctx context.Context, username string, err error) error {
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	if _, err := s.IsAdmin(ctx, username); err != nil {
		return err
	}
	return ErrLastAdmin
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT username, admin, created_at FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.Username, &u.Admin, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreateSession(ctx context.Context, idHash, username string, expiresAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (id_hash, username, expires_at) VALUES (?, ?, ?)`, idHash, username, expiresAt)
	return err
}

// SessionUser returns the username of a valid, unexpired session.
func (s *Store) SessionUser(ctx context.Context, idHash string, now int64) (string, error) {
	var u string
	err := s.db.QueryRowContext(ctx,
		`SELECT username FROM sessions WHERE id_hash = ? AND expires_at > ?`, idHash, now).Scan(&u)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return u, err
}

func (s *Store) DeleteSession(ctx context.Context, idHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, idHash)
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, username string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE username = ?`, username)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now)
	return err
}

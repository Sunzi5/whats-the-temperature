package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
)

var usernameRe = regexp.MustCompile(`^[a-z0-9_.-]{2,32}$`)

func ValidUsername(s string) bool { return usernameRe.MatchString(s) }

type User struct {
	Username  string
	CreatedAt int64
}

func (s *Store) CreateUser(ctx context.Context, username, hash string, now int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)`, username, hash, now)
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

func (s *Store) DeleteUser(ctx context.Context, username string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM users WHERE username = ?`, username))
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT username, created_at FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.Username, &u.CreatedAt); err != nil {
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

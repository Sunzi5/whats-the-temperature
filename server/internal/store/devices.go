package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
)

var (
	slugRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)
	idRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func ValidSlug(s string) bool     { return slugRe.MatchString(s) }
func ValidDeviceID(s string) bool { return idRe.MatchString(s) }

type Device struct {
	ID           string
	Slug         string
	Name         string
	IngestSecret string
	FWVersion    *string
	LastSeenAt   *int64
	Public       bool
	CreatedAt    int64
}

const deviceCols = `id, slug, name, ingest_secret, fw_version, last_seen_at, public, created_at`

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var fw sql.NullString
	var seen sql.NullInt64
	err := row.Scan(&d.ID, &d.Slug, &d.Name, &d.IngestSecret, &fw, &seen, &d.Public, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	if fw.Valid {
		d.FWVersion = &fw.String
	}
	if seen.Valid {
		d.LastSeenAt = &seen.Int64
	}
	return d, err
}

func (s *Store) CreateDevice(ctx context.Context, d Device) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO devices (id, slug, name, ingest_secret, created_at) VALUES (?, ?, ?, ?, ?)`,
		d.ID, d.Slug, d.Name, d.IngestSecret, d.CreatedAt)
	if isConstraint(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) Device(ctx context.Context, id string) (Device, error) {
	return scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
}

func (s *Store) DeviceBySlug(ctx context.Context, slug string) (Device, error) {
	return scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE slug = ?`, slug))
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY name, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) SetSlug(ctx context.Context, id, slug string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE devices SET slug = ? WHERE id = ?`, slug, id))
}

func (s *Store) SetSecret(ctx context.Context, id, secret string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE devices SET ingest_secret = ? WHERE id = ?`, secret, id))
}

func (s *Store) SetPublic(ctx context.Context, id string, public bool) error {
	return affected(s.db.ExecContext(ctx, `UPDATE devices SET public = ? WHERE id = ?`, public, id))
}

func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	return affected(s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id))
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func ValidDeviceID(s string) bool { return idRe.MatchString(s) }

type Device struct {
	ID           string
	Name         string
	IngestSecret string
	FWVersion    *string
	LastSeenAt   *int64
	Public       bool
	CreatedAt    int64
}

const deviceCols = `id, name, ingest_secret, fw_version, last_seen_at, public, created_at`

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var fw sql.NullString
	var seen sql.NullInt64
	err := row.Scan(&d.ID, &d.Name, &d.IngestSecret, &fw, &seen, &d.Public, &d.CreatedAt)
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
		`INSERT INTO devices (id, name, ingest_secret, public, created_at) VALUES (?, ?, ?, ?, ?)`,
		d.ID, d.Name, d.IngestSecret, d.Public, d.CreatedAt)
	if isConstraint(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) Device(ctx context.Context, id string) (Device, error) {
	return scanDevice(s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY name, id`)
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

func (s *Store) SetName(ctx context.Context, id, name string) error {
	return affected(s.db.ExecContext(ctx, `UPDATE devices SET name = ? WHERE id = ?`, name, id))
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

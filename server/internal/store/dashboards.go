package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
)

var dashboardRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

func ValidDashboardName(s string) bool { return dashboardRe.MatchString(s) }

// DashboardPublic reports whether a dashboard is public. Dashboards without a row are private.
func (s *Store) DashboardPublic(ctx context.Context, name string) (bool, error) {
	var public bool
	err := s.db.QueryRowContext(ctx, `SELECT public FROM dashboards WHERE name = ?`, name).Scan(&public)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return public, err
}

func (s *Store) SetDashboardPublic(ctx context.Context, name string, public bool) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO dashboards (name, public) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET public = excluded.public`,
		name, public)
	return err
}

// DashboardFlags returns the public flag of every dashboard with a row.
func (s *Store) DashboardFlags(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, public FROM dashboards`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		var public bool
		if err := rows.Scan(&name, &public); err != nil {
			return nil, err
		}
		out[name] = public
	}
	return out, rows.Err()
}

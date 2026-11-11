package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

const (
	// RawRetention is how long raw samples are kept before Compact averages them.
	RawRetention = 365 * 86400
	// CompactStep is the block size (seconds) of compacted samples.
	CompactStep = 300
)

// Compact replaces raw samples with ts < before (floored to a UTC day) by one
// averaged sample per device and CompactStep block. Each day is compacted in
// its own transaction; progress is stored in meta.compacted_until, so reruns
// do nothing. It returns the number of days processed and rows removed.
func (s *Store) Compact(ctx context.Context, before int64) (days int, removed int64, err error) {
	before -= mod(before, 86400)
	var cur int64
	var v string
	err = s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'compacted_until'`).Scan(&v)
	if err == nil {
		if cur, err = strconv.ParseInt(v, 10, 64); err != nil {
			return 0, 0, fmt.Errorf("meta compacted_until: %w", err)
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		cur = -1 << 62
	} else {
		return 0, 0, err
	}
	devices, err := s.deviceIDs(ctx)
	if err != nil {
		return 0, 0, err
	}
	for cur < before {
		next, ok, err := s.nextSample(ctx, devices, cur, before)
		if err != nil {
			return days, removed, err
		}
		if !ok {
			break
		}
		day := next - mod(next, 86400)
		n, err := s.compactDay(ctx, devices, day)
		if err != nil {
			return days, removed, err
		}
		days++
		removed += n
		cur = day + 86400
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO meta (key, value) VALUES ('compacted_until', ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value WHERE CAST(value AS INTEGER) < CAST(excluded.value AS INTEGER)`,
		strconv.FormatInt(before, 10))
	return days, removed, err
}

func (s *Store) deviceIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM devices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// nextSample returns the smallest ts in [from, before) over all devices.
func (s *Store) nextSample(ctx context.Context, devices []string, from, before int64) (int64, bool, error) {
	var best int64
	found := false
	for _, id := range devices {
		var ts sql.NullInt64
		if err := s.db.QueryRowContext(ctx,
			`SELECT MIN(ts) FROM samples WHERE device_id = ? AND ts >= ? AND ts < ?`, id, from, before).Scan(&ts); err != nil {
			return 0, false, err
		}
		if ts.Valid && (!found || ts.Int64 < best) {
			best, found = ts.Int64, true
		}
	}
	return best, found, nil
}

func (s *Store) compactDay(ctx context.Context, devices []string, day int64) (removed int64, err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	commit := false
	defer func() {
		if !commit {
			conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	end := day + 86400
	for _, id := range devices {
		rows, err := conn.QueryContext(ctx,
			`SELECT ts - ts % ?1 AS b, AVG(temperature), AVG(humidity) FROM samples
			 WHERE device_id = ?2 AND ts >= ?3 AND ts < ?4 GROUP BY b ORDER BY b`, CompactStep, id, day, end)
		if err != nil {
			return 0, err
		}
		var agg []Sample
		for rows.Next() {
			var sm Sample
			var h sql.NullFloat64
			if err := rows.Scan(&sm.TS, &sm.Temperature, &h); err != nil {
				rows.Close()
				return 0, err
			}
			if h.Valid {
				sm.Humidity = &h.Float64
			}
			agg = append(agg, sm)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
		if len(agg) == 0 {
			continue
		}
		res, err := conn.ExecContext(ctx, `DELETE FROM samples WHERE device_id = ? AND ts >= ? AND ts < ?`, id, day, end)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		for _, sm := range agg {
			if _, err := conn.ExecContext(ctx,
				`INSERT INTO samples (device_id, ts, temperature, humidity) VALUES (?, ?, ?, ?)`,
				id, sm.TS, sm.Temperature, sm.Humidity); err != nil {
				return 0, err
			}
		}
		removed += n - int64(len(agg))
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO meta (key, value) VALUES ('compacted_until', ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(end, 10)); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return 0, err
	}
	commit = true
	return removed, nil
}

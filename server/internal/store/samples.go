package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Woife5/whats-the-temperature/server/internal/mq135"
)

type Sample struct {
	TS          int64
	Temperature float64
	Humidity    *float64
	GasRaw      *int64
	RSSI        *int64
}

type Point struct {
	TS          int64    `json:"ts"`
	Temperature float64  `json:"temperature"`
	Humidity    *float64 `json:"humidity"`
	GasPPM      *float64 `json:"gas_ppm"`
}

// MaxPoints is the maximum number of points returned by Points.
const MaxPoints = 10000

var ErrTooManyPoints = errors.New("too many points")

// InsertSample stores a sample (duplicates per device and second are ignored)
// and updates the device's last_seen_at and fw_version.
func (s *Store) InsertSample(ctx context.Context, deviceID string, sm Sample, fw *string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO samples (device_id, ts, temperature, humidity, gas_raw, rssi) VALUES (?, ?, ?, ?, ?, ?)`,
		deviceID, sm.TS, sm.Temperature, sm.Humidity, sm.GasRaw, sm.RSSI); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE devices SET last_seen_at = ?, fw_version = COALESCE(?, fw_version) WHERE id = ?`,
		sm.TS, fw, deviceID); err != nil {
		return err
	}
	return tx.Commit()
}

func scanSample(row interface{ Scan(...any) error }) (Sample, error) {
	var sm Sample
	var h sql.NullFloat64
	var g, r sql.NullInt64
	if err := row.Scan(&sm.TS, &sm.Temperature, &h, &g, &r); err != nil {
		return sm, err
	}
	if h.Valid {
		sm.Humidity = &h.Float64
	}
	if g.Valid {
		sm.GasRaw = &g.Int64
	}
	if r.Valid {
		sm.RSSI = &r.Int64
	}
	return sm, nil
}

func (s *Store) LatestSample(ctx context.Context, deviceID string) (Sample, error) {
	sm, err := scanSample(s.db.QueryRowContext(ctx,
		`SELECT ts, temperature, humidity, gas_raw, rssi FROM samples WHERE device_id = ? ORDER BY ts DESC LIMIT 1`, deviceID))
	if errors.Is(err, sql.ErrNoRows) {
		return sm, ErrNotFound
	}
	return sm, err
}

// Samples returns raw samples with from <= ts <= to in ascending order, at most limit rows.
func (s *Store) Samples(ctx context.Context, deviceID string, from, to int64, limit int) ([]Sample, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ts, temperature, humidity, gas_raw, rssi FROM samples
		 WHERE device_id = ? AND ts >= ? AND ts <= ? ORDER BY ts LIMIT ?`, deviceID, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sample
	for rows.Next() {
		sm, err := scanSample(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sm)
	}
	return out, rows.Err()
}

// GasPPM computes the CO2-equivalent estimate of a sample, nil if unknown.
func GasPPM(sm Sample, r0 *float64) *float64 {
	if sm.GasRaw == nil || sm.Humidity == nil || r0 == nil {
		return nil
	}
	v, ok := mq135.PPM(int(*sm.GasRaw), sm.Temperature, *sm.Humidity, *r0)
	if !ok {
		return nil
	}
	return &v
}

// Points returns samples in [from, to], raw for step <= 60, otherwise averaged
// per step-second bucket (bucket ts = start of the bucket).
func (s *Store) Points(ctx context.Context, deviceID string, from, to, step int64, r0 *float64) ([]Point, error) {
	limit := -1
	if step <= 60 {
		limit = MaxPoints + 1
	}
	rows, err := s.Samples(ctx, deviceID, from, to, limit)
	if err != nil {
		return nil, err
	}
	pts := make([]Point, len(rows))
	for i, sm := range rows {
		pts[i] = Point{TS: sm.TS, Temperature: sm.Temperature, Humidity: sm.Humidity, GasPPM: GasPPM(sm, r0)}
	}
	if step > 60 {
		pts = Bucket(pts, step)
	}
	if len(pts) > MaxPoints {
		return nil, ErrTooManyPoints
	}
	return pts, nil
}

// Bucket averages ascending points per step-second bucket. Null values are
// ignored; a field that is null in the whole bucket stays null.
func Bucket(pts []Point, step int64) []Point {
	var out []Point
	type acc struct {
		sum float64
		n   int
	}
	var t, h, g acc
	cur := int64(-1)
	var started bool
	avg := func(a acc) *float64 {
		if a.n == 0 {
			return nil
		}
		v := a.sum / float64(a.n)
		return &v
	}
	flush := func() {
		if !started {
			return
		}
		out = append(out, Point{TS: cur, Temperature: t.sum / float64(t.n), Humidity: avg(h), GasPPM: avg(g)})
		t, h, g = acc{}, acc{}, acc{}
	}
	for _, p := range pts {
		b := p.TS - mod(p.TS, step)
		if !started || b != cur {
			flush()
			cur, started = b, true
		}
		t.sum += p.Temperature
		t.n++
		if p.Humidity != nil {
			h.sum += *p.Humidity
			h.n++
		}
		if p.GasPPM != nil {
			g.sum += *p.GasPPM
			g.n++
		}
	}
	flush()
	return out
}

func mod(a, b int64) int64 {
	m := a % b
	if m < 0 {
		m += b
	}
	return m
}

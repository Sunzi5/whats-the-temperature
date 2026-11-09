package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

var ctx = context.Background()

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func ptr[T any](v T) *T { return &v }

func addDevice(t *testing.T, s *Store, id, slug string) {
	t.Helper()
	if err := s.CreateDevice(ctx, Device{ID: id, Slug: slug, Name: id, IngestSecret: "secret", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateEmpty(t *testing.T) {
	s, _ := openTest(t)
	v, err := s.Version(ctx)
	if err != nil || v != len(migrations) {
		t.Fatalf("version = %d, %v", v, err)
	}
}

func TestMigrateExisting(t *testing.T) {
	s, path := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	s.Close()

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if _, err := s2.Device(ctx, "wtt-1"); err != nil {
		t.Fatalf("device lost after reopen: %v", err)
	}
	v, _ := s2.Version(ctx)
	if v != len(migrations) {
		t.Fatalf("version = %d", v)
	}
}

func TestMigrateFromVersionZeroWithPartialSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(migrations[0] + "PRAGMA user_version = 1;"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO devices (id, slug, name, ingest_secret, created_at) VALUES ('a','aa','A','s',1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Device(ctx, "a"); err != nil {
		t.Fatal(err)
	}
}

func TestRefuseNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.db")
	db, _ := sql.Open("sqlite", path)
	if _, err := db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if s, err := Open(path); err == nil {
		s.Close()
		t.Fatal("expected error for newer schema")
	}
}

func TestDuplicateSampleIgnored(t *testing.T) {
	s, _ := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	if err := s.InsertSample(ctx, "wtt-1", Sample{TS: 100, Temperature: 20}, ptr("1.0")); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertSample(ctx, "wtt-1", Sample{TS: 100, Temperature: 30}, ptr("1.1")); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Samples(ctx, "wtt-1", 0, 1000, -1)
	if err != nil || len(rows) != 1 || rows[0].Temperature != 20 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	d, _ := s.Device(ctx, "wtt-1")
	if *d.FWVersion != "1.1" || *d.LastSeenAt != 100 {
		t.Fatalf("device = %+v", d)
	}
}

func TestBucketAveraging(t *testing.T) {
	s, _ := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	data := []Sample{
		{TS: 0, Temperature: 10, Humidity: ptr(40.0)},
		{TS: 60, Temperature: 20},
		{TS: 240, Temperature: 30, Humidity: ptr(50.0)},
		{TS: 299, Temperature: 31, Humidity: ptr(60.0)},
		{TS: 600, Temperature: 5},
	}
	for _, sm := range data {
		if err := s.InsertSample(ctx, "wtt-1", sm, nil); err != nil {
			t.Fatal(err)
		}
	}
	pts, err := s.Points(ctx, "wtt-1", 0, 1000, 300, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 2 {
		t.Fatalf("pts = %+v", pts)
	}
	if pts[0].TS != 0 || pts[0].Temperature != 22.75 || *pts[0].Humidity != 50 || pts[0].GasPPM != nil {
		t.Fatalf("bucket 0 = %+v", pts[0])
	}
	if pts[1].TS != 600 || pts[1].Temperature != 5 || pts[1].Humidity != nil {
		t.Fatalf("bucket 1 = %+v", pts[1])
	}

	raw, _ := s.Points(ctx, "wtt-1", 60, 299, 0, nil)
	if len(raw) != 3 || raw[0].TS != 60 || raw[2].TS != 299 {
		t.Fatalf("raw = %+v", raw)
	}
}

func TestGasPPMUsesR0(t *testing.T) {
	s, _ := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	s.InsertSample(ctx, "wtt-1", Sample{TS: 1, Temperature: 22.41, Humidity: ptr(47.2), GasRaw: ptr(int64(312))}, nil)
	pts, _ := s.Points(ctx, "wtt-1", 0, 10, 0, nil)
	if pts[0].GasPPM != nil {
		t.Fatal("gas_ppm without R0 should be nil")
	}
	pts, _ = s.Points(ctx, "wtt-1", 0, 10, 0, ptr(76.63))
	if pts[0].GasPPM == nil || int(*pts[0].GasPPM) != 3032 {
		t.Fatalf("gas_ppm = %v", pts[0].GasPPM)
	}
}

func TestCascadeDeletes(t *testing.T) {
	s, _ := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	s.InsertSample(ctx, "wtt-1", Sample{TS: 1, Temperature: 20}, nil)
	if err := s.DeleteDevice(ctx, "wtt-1"); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n)
	if n != 0 {
		t.Fatalf("samples left: %d", n)
	}

	s.CreateUser(ctx, "alice", "hash", 1)
	s.CreateSession(ctx, "h1", "alice", 100)
	if err := s.DeleteUser(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, "h1", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session survived user delete: %v", err)
	}
}

func TestSessions(t *testing.T) {
	s, _ := openTest(t)
	s.CreateUser(ctx, "alice", "hash", 1)
	s.CreateSession(ctx, "h1", "alice", 100)
	s.CreateSession(ctx, "h2", "alice", 50)
	if u, err := s.SessionUser(ctx, "h1", 99); err != nil || u != "alice" {
		t.Fatalf("u=%q err=%v", u, err)
	}
	if _, err := s.SessionUser(ctx, "h1", 100); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired session accepted")
	}
	s.DeleteExpiredSessions(ctx, 60)
	if _, err := s.SessionUser(ctx, "h2", 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired session not deleted")
	}
	if n, _ := s.DeleteUserSessions(ctx, "alice"); n != 1 {
		t.Fatalf("deleted %d", n)
	}
}

func TestDeviceConflictsAndSlug(t *testing.T) {
	s, _ := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	if err := s.CreateDevice(ctx, Device{ID: "wtt-2", Slug: "one", Name: "x", IngestSecret: "s", CreatedAt: 1}); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	addDevice(t, s, "wtt-2", "two")
	if err := s.SetSlug(ctx, "wtt-2", "one"); !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	if err := s.SetSlug(ctx, "nope", "x1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := s.SetSlug(ctx, "wtt-2", "deux"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeviceBySlug(ctx, "two"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old slug still resolves")
	}
}

func TestBackup(t *testing.T) {
	s, _ := openTest(t)
	addDevice(t, s, "wtt-1", "one")
	dst := filepath.Join(t.TempDir(), "backup.db")
	if err := s.Backup(ctx, dst); err != nil {
		t.Fatal(err)
	}
	b, err := Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.Device(ctx, "wtt-1"); err != nil {
		t.Fatal(err)
	}
}

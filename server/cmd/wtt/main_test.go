package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
)

func cmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(args, &out)
	return out.String(), err
}

func TestCLI(t *testing.T) {
	auth.Iterations = 1000
	t.Setenv("WTT_DB_PATH", filepath.Join(t.TempDir(), "cli.db"))

	out, err := cmd(t, "device", "create", "--id", "wtt-a3f9", "--slug", "wolfgang", "--name", "Wolfgang's office")
	if err != nil || !strings.Contains(out, `#define DEVICE_ID     "wtt-a3f9"`) || !strings.Contains(out, "#define DEVICE_SECRET") {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if _, err := cmd(t, "device", "create", "--id", "wtt-x", "--slug", "wolfgang", "--name", "x"); err == nil {
		t.Fatal("duplicate slug accepted")
	}
	if _, err := cmd(t, "device", "create", "--id", "wtt-x", "--slug", "No Caps", "--name", "x"); err == nil {
		t.Fatal("invalid slug accepted")
	}
	if _, err := cmd(t, "device", "set-slug", "--id", "wtt-a3f9", "--slug", "wolf"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "samples", "seed", "--device", "wtt-a3f9", "--days", "1"); err != nil {
		t.Fatal(err)
	}
	out, err = cmd(t, "device", "calibrate", "--id", "wtt-a3f9", "--from", "0", "--to", "99999999999")
	if err != nil || !strings.Contains(out, "median of 1440 samples") {
		t.Fatalf("calibrate: %v %s", err, out)
	}
	if _, err := cmd(t, "device", "set-r0", "--id", "wtt-a3f9", "--r0", "-1"); err == nil {
		t.Fatal("negative r0 accepted")
	}
	out, _ = cmd(t, "device", "list")
	if !strings.Contains(out, "wolf ") || !strings.Contains(out, "seed") {
		t.Fatalf("list:\n%s", out)
	}

	out, err = cmd(t, "user", "create", "--username", "alice")
	if err != nil || !strings.Contains(out, "Password: ") {
		t.Fatalf("user create: %v %s", err, out)
	}
	if _, err := cmd(t, "user", "set-password", "--username", "bob"); err == nil {
		t.Fatal("set-password for unknown user succeeded")
	}
	if _, err := cmd(t, "user", "logout-all", "--username", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "user", "delete", "--username", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "device", "delete", "--id", "wtt-a3f9"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "device", "delete", "--id", "wtt-a3f9"); err == nil {
		t.Fatal("deleting a missing device succeeded")
	}
	if _, err := cmd(t, "backup", filepath.Join(t.TempDir(), "b.db")); err != nil {
		t.Fatal(err)
	}
}

func TestSeedRefusesData(t *testing.T) {
	t.Setenv("WTT_DB_PATH", "/data/wtt.db")
	c := &cli{}
	c.cfg.DBPath = "/data/wtt.db"
	if err := c.seed(t.Context(), []string{"--device", "x"}); err == nil || !strings.Contains(err.Error(), "/data") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseTime(t *testing.T) {
	for _, s := range []string{"1762700000", "2026-11-09T18:00:00+01:00", "2026-11-09 18:00"} {
		if _, err := parseTime(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	if v, _ := parseTime("2026-11-09T18:00:00+01:00"); v != 1794243600 {
		t.Errorf("rfc3339 = %d", v)
	}
	if _, err := parseTime("yesterday"); err == nil {
		t.Error("garbage accepted")
	}
}

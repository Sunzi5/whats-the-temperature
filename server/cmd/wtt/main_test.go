package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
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

	out, err := cmd(t, "device", "create", "--id", "wtt-a3f9", "--name", "Wolfgang's office")
	if err != nil || !strings.Contains(out, `#define DEVICE_ID     "wtt-a3f9"`) || !strings.Contains(out, "#define DEVICE_SECRET") {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if _, err := cmd(t, "device", "create", "--id", "wtt-a3f9", "--name", "x"); err == nil {
		t.Fatal("duplicate id accepted")
	}
	if _, err := cmd(t, "device", "create", "--id", "No Caps", "--name", "x"); err == nil {
		t.Fatal("invalid id accepted")
	}
	if _, err := cmd(t, "device", "set-name", "--id", "wtt-a3f9", "--name", "Wolf's den"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "device", "set-name", "--id", "nope", "--name", "x"); err == nil {
		t.Fatal("set-name on unknown device succeeded")
	}
	if _, err := cmd(t, "device", "set-name", "--id", "wtt-a3f9"); err == nil {
		t.Fatal("set-name without --name succeeded")
	}
	if _, err := cmd(t, "samples", "seed", "--device", "wtt-a3f9", "--days", "1"); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd(t, "samples", "compact"); err != nil || !strings.Contains(out, "Compacted 0 day(s)") {
		t.Fatalf("compact: %v %s", err, out)
	}
	if _, err := cmd(t, "device", "set-public", "--id", "wtt-a3f9", "--public", "true"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "device", "set-public", "--id", "wtt-a3f9", "--public", "maybe"); err == nil {
		t.Fatal("invalid --public accepted")
	}
	if _, err := cmd(t, "device", "set-public", "--id", "nope", "--public", "true"); err == nil {
		t.Fatal("set-public on unknown device succeeded")
	}
	out, _ = cmd(t, "device", "list")
	if !strings.Contains(out, "Wolf's den") || !strings.Contains(out, "seed") || !strings.Contains(out, "true") {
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
	if _, err := cmd(t, "dashboard", "list"); err != nil {
		t.Fatal(err)
	}
	if _, err := cmd(t, "dashboard", "set-public", "--name", "not-embedded", "--public", "true"); err == nil {
		t.Fatal("set-public on unknown dashboard succeeded")
	}
	if _, err := cmd(t, "backup", filepath.Join(t.TempDir(), "b.db")); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardCommands(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out bytes.Buffer
	c := &cli{st: st, out: &out, web: fstest.MapFS{
		"dashboards/party/index.html": {Data: []byte("x")},
		"dashboards/Nope/index.html":  {Data: []byte("x")},
	}}
	ctx := t.Context()
	if err := c.dashboard(ctx, "set-public", []string{"--name", "party", "--public", "true"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--name", "Nope", "--public", "true"}, {"--name", "party", "--public", "maybe"}, {"--name", "party"}} {
		if err := c.dashboard(ctx, "set-public", args); err == nil {
			t.Errorf("set-public %v succeeded", args)
		}
	}
	if err := st.SetDashboardPublic(ctx, "old", false); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := c.dashboard(ctx, "list", nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[1], "party") || !strings.Contains(lines[1], "true") || !strings.Contains(lines[1], "/d/party/") ||
		!strings.Contains(lines[2], "old") || !strings.Contains(lines[2], "(folder missing)") {
		t.Fatalf("list:\n%s", out.String())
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

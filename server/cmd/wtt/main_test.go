package main

import (
	"bytes"
	"path/filepath"
	"regexp"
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
	if out, err := cmd(t, "user", "create", "--username", "root", "--admin"); err != nil || !strings.Contains(out, "Password: ") {
		t.Fatalf("admin create: %v %s", err, out)
	}
	if out, _ := cmd(t, "user", "list"); !regexp.MustCompile(`alice\s+false`).MatchString(out) || !regexp.MustCompile(`root\s+true`).MatchString(out) {
		t.Fatalf("user list:\n%s", out)
	}
	if _, err := cmd(t, "user", "set-admin", "--username", "alice", "--admin", "yes please"); err == nil {
		t.Fatal("invalid --admin accepted")
	}
	if _, err := cmd(t, "user", "set-admin", "--username", "bob", "--admin", "true"); err == nil {
		t.Fatal("set-admin for unknown user succeeded")
	}
	if _, err := cmd(t, "user", "set-admin", "--username", "alice", "--admin", "true"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"alice", "root"} {
		if _, err := cmd(t, "user", "set-admin", "--username", u, "--admin", "false"); err != nil {
			t.Fatalf("CLI may remove the last admin: %v", err)
		}
	}
	if out, _ := cmd(t, "user", "list"); strings.Contains(out, "true") {
		t.Fatalf("admins left:\n%s", out)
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
	if _, err := cmd(t, "dashboard", "set-public", "--name", "x", "--public", "true"); err == nil {
		t.Fatal("dashboard set-public still exists")
	}
	if _, err := cmd(t, "backup", filepath.Join(t.TempDir(), "b.db")); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardCommands(t *testing.T) {
	var out bytes.Buffer
	c := &cli{out: &out, web: fstest.MapFS{
		"dashboards/party/index.html": {Data: []byte("x")},
		"dashboards/party/PUBLIC":     {},
		"dashboards/quiet/index.html": {Data: []byte("x")},
		"dashboards/Nope/index.html":  {Data: []byte("x")},
	}}
	if err := c.dashboard("list", nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[1], "party") || !strings.Contains(lines[1], "true") || !strings.Contains(lines[1], "/d/party/") ||
		!strings.Contains(lines[2], "quiet") || !strings.Contains(lines[2], "false") {
		t.Fatalf("list:\n%s", out.String())
	}
	if err := c.dashboard("set-public", []string{"--name", "party", "--public", "true"}); err == nil {
		t.Fatal("set-public succeeded")
	}
}

func TestDeleteSamples(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "del.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	base := int64(1764763200) // 2025-12-03 12:00 UTC
	for _, id := range []string{"a", "b"} {
		if err := st.CreateDevice(ctx, store.Device{ID: id, Name: id, IngestSecret: "s", CreatedAt: base}); err != nil {
			t.Fatal(err)
		}
		for i := int64(0); i < 180; i++ {
			if err := st.InsertSample(ctx, id, store.Sample{TS: base + i*60, Temperature: 20}, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	count := func(id string) int64 {
		n, _, _, err := st.SampleRange(ctx, id, 0, 1<<62)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	del := func(input string, args ...string) (string, error) {
		var out bytes.Buffer
		c := &cli{st: st, in: strings.NewReader(input), out: &out}
		err := c.deleteSamples(ctx, args)
		return out.String(), err
	}

	out, err := del("n\n", "--device", "a", "--from", "2025-12-03 13:00", "--to", "2025-12-03 14:30")
	if err != nil || !strings.Contains(out, "90 samples") || !strings.Contains(out, "first 2025-12-03 13:00 UTC") ||
		!strings.Contains(out, "last  2025-12-03 14:29 UTC") || !strings.Contains(out, "Aborted") || count("a") != 180 {
		t.Fatalf("refused: %v\n%s", err, out)
	}
	out, err = del("y\n", "--device", "a", "--from", "2025-12-03 13:00", "--to", "2025-12-03 14:30")
	if err != nil || !strings.Contains(out, "Deleted 90 samples") || count("a") != 90 || count("b") != 180 {
		t.Fatalf("window: %v\n%s", err, out)
	}
	if out, err = del("", "--device", "a", "--from", "2025-12-03 13:00", "--to", "2025-12-03 14:30"); err != nil || !strings.Contains(out, "No samples") {
		t.Fatalf("empty: %v\n%s", err, out)
	}
	if out, err = del("", "--device", "a", "--yes"); err != nil || !strings.Contains(out, "Deleted 90 samples") || count("a") != 0 || count("b") != 180 {
		t.Fatalf("all: %v\n%s", err, out)
	}
	if _, err = del("", "--device", "nope", "--yes"); err == nil {
		t.Fatal("unknown device accepted")
	}
	if _, err = del("", "--device", "b", "--from", "yesterday"); err == nil {
		t.Fatal("bad time accepted")
	}
	if _, err = del("", "--device", "b", "--from", "2025-12-03 14:00", "--to", "2025-12-03 13:00"); err == nil {
		t.Fatal("from after to accepted")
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

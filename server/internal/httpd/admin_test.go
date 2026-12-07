package httpd

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

// loginAs creates a user and returns a session cookie value.
func (e *env) loginAs(user string, admin bool) string {
	e.t.Helper()
	hash, _ := auth.HashPassword(password)
	if err := e.st.CreateUser(ctx, user, hash, admin, 1); err != nil {
		e.t.Fatal(err)
	}
	w := e.loginReq(user, password, true)
	c := sessionFrom(w)
	if c == nil {
		e.t.Fatalf("login %s: %d", user, w.Code)
	}
	return c.Value
}

func (e *env) admin(method, path, body, cookie string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(req{method: method, path: path, body: body, https: true, cookie: cookie, header: map[string]string{
		"Content-Type": "application/json", "Origin": "https://example.com", "Sec-Fetch-Site": "same-origin",
	}})
}

var adminRoutes = []struct{ method, path, body string }{
	{"GET", "/admin", ""},
	{"GET", "/admin/", ""},
	{"GET", "/admin/admin.js", ""},
	{"GET", "/api/admin/devices", ""},
	{"POST", "/api/admin/devices", `{"id":"x","name":"X"}`},
	{"PATCH", "/api/admin/devices/wtt-a", `{"name":"Y"}`},
	{"DELETE", "/api/admin/devices/wtt-a", ""},
	{"GET", "/api/admin/devices/wtt-a/samples?from=0&to=10", ""},
	{"DELETE", "/api/admin/devices/wtt-a/samples?from=0&to=10", ""},
	{"GET", "/api/admin/users", ""},
	{"POST", "/api/admin/users", `{"username":"zed"}`},
	{"PATCH", "/api/admin/users/alice", `{"admin":true}`},
	{"DELETE", "/api/admin/users/alice", ""},
	{"POST", "/api/admin/users/alice/reset-password", ""},
	{"POST", "/api/admin/users/alice/logout", ""},
}

func TestAdminAccess(t *testing.T) {
	e := newEnv(t, false)
	user := e.login()
	root := e.loginAs("root", true)

	for _, r := range adminRoutes {
		anon := e.admin(r.method, r.path, r.body, "")
		if isAPI(r.path) {
			if anon.Code != http.StatusUnauthorized || anon.Body.String() != "{\"error\":\"unauthorized\"}\n" {
				t.Errorf("anon %s %s: %d %q", r.method, r.path, anon.Code, anon.Body)
			}
		} else if anon.Code != http.StatusSeeOther || !strings.HasPrefix(anon.Header().Get("Location"), "/login?next=") {
			t.Errorf("anon %s %s: %d %q", r.method, r.path, anon.Code, anon.Header().Get("Location"))
		}

		w := e.admin(r.method, r.path, r.body, user)
		if w.Code != http.StatusNotFound || w.Body.String() != "404 page not found\n" {
			t.Errorf("non-admin %s %s: %d %q", r.method, r.path, w.Code, w.Body)
		}
	}
	if w := e.admin("GET", "/api/nimda/devices", "", user); w.Code != http.StatusNotFound || w.Body.String() != "404 page not found\n" {
		t.Errorf("unknown route: %d %q", w.Code, w.Body)
	}
	if d, _ := e.st.Device(ctx, "wtt-a"); d.Name != "Alice" {
		t.Fatal("non-admin changed a device")
	}

	for p, want := range map[string]string{"/admin/": "ADMIN", "/admin/admin.js": "ADMINJS"} {
		if w := e.admin("GET", p, "", root); w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("admin %s: %d %q", p, w.Code, w.Body)
		}
	}
	if w := e.admin("GET", "/admin", "", root); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/admin/" {
		t.Errorf("/admin: %d", w.Code)
	}
	if w := e.admin("GET", "/api/dashboards", "", user); w.Code != http.StatusOK {
		t.Errorf("non-admin /api/dashboards: %d", w.Code)
	}
	if me := decode[meJSON](t, e.admin("GET", "/api/me", "", user)); me.Username != "alice" || me.Admin {
		t.Errorf("me = %+v", me)
	}
	if me := decode[meJSON](t, e.admin("GET", "/api/me", "", root)); me.Username != "root" || !me.Admin {
		t.Errorf("me = %+v", me)
	}

	// Admin rights are checked per request, not per session.
	e.st.SetAdmin(ctx, "root", false, false)
	if w := e.admin("GET", "/api/admin/users", "", root); w.Code != http.StatusNotFound {
		t.Errorf("demoted admin: %d", w.Code)
	}
}

func TestAdminDeviceFlow(t *testing.T) {
	e := newEnv(t, false)
	var logs bytes.Buffer
	e.srv.log = slog.New(slog.NewTextHandler(&logs, nil))
	root := e.loginAs("root", true)

	if w := e.admin("POST", "/api/admin/devices", `{"id":"bad id","name":"X"}`, root); w.Code != http.StatusBadRequest {
		t.Errorf("bad id: %d", w.Code)
	}
	if w := e.admin("POST", "/api/admin/devices", `{"id":"new","name":"  "}`, root); w.Code != http.StatusBadRequest {
		t.Errorf("blank name: %d", w.Code)
	}
	if w := e.admin("POST", "/api/admin/devices", `{"id":"wtt-a","name":"X"}`, root); w.Code != http.StatusConflict {
		t.Errorf("duplicate: %d", w.Code)
	}
	w := e.admin("POST", "/api/admin/devices", `{"id":"new","name":"New room"}`, root)
	created := decode[secretJSON](t, w)
	if w.Code != http.StatusCreated || created.ID != "new" || created.Name != "New room" || created.Public || len(created.Secret) < 32 {
		t.Fatalf("create: %d %+v", w.Code, created)
	}
	w = e.admin("POST", "/api/admin/devices", `{"id":"pub","name":"Public room","public":true}`, root)
	if pub := decode[secretJSON](t, w); w.Code != http.StatusCreated || !pub.Public {
		t.Fatalf("create public: %d %+v", w.Code, pub)
	}
	if w := e.do(req{path: "/api/devices/pub", https: true}); w.Code != http.StatusOK {
		t.Errorf("public device without session: %d", w.Code)
	}

	for i := range int64(5) {
		body := `{"temperature":21.5}`
		e.now = e.now.Add(60e9)
		if w := e.ingest("new", created.Secret, body); w.Code != http.StatusNoContent {
			t.Fatalf("ingest %d: %d %s", i, w.Code, w.Body)
		}
	}

	w = e.admin("PATCH", "/api/admin/devices/new", `{"name":"Renamed","public":true}`, root)
	if d := decode[adminDeviceJSON](t, w); d.Name != "Renamed" || !d.Public {
		t.Fatalf("patch: %+v", d)
	}
	if w := e.admin("PATCH", "/api/admin/devices/nope", `{"name":"X"}`, root); w.Code != http.StatusNotFound {
		t.Errorf("patch unknown: %d", w.Code)
	}

	start := e.now.Unix() - 5*60
	q := "?from=" + itoa(start+2*60) + "&to=" + itoa(start+5*60)
	p := decode[sampleRangeJSON](t, e.admin("GET", "/api/admin/devices/new/samples"+q, "", root))
	if p.Count != 3 || p.First == nil || p.First.TS != start+2*60 || p.Last.TS != start+4*60 {
		t.Fatalf("preview: %+v", p)
	}
	if w := e.admin("GET", "/api/admin/devices/new/samples?from=10&to=5", "", root); w.Code != http.StatusBadRequest {
		t.Errorf("inverted range: %d", w.Code)
	}
	if w := e.admin("DELETE", "/api/admin/devices/nope/samples"+q, "", root); w.Code != http.StatusNotFound {
		t.Errorf("unknown device samples: %d", w.Code)
	}
	del := decode[map[string]int64](t, e.admin("DELETE", "/api/admin/devices/new/samples"+q, "", root))
	if del["deleted"] != 3 {
		t.Fatalf("deleted = %v", del)
	}
	if n, _, _, _ := e.st.SampleRange(ctx, "new", 0, e.now.Unix()+1); n != 2 {
		t.Fatalf("remaining samples = %d", n)
	}

	if w := e.admin("DELETE", "/api/admin/devices/new", "", root); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	if _, err := e.st.Device(ctx, "new"); err != store.ErrNotFound {
		t.Fatalf("device still there: %v", err)
	}
	if w := e.admin("DELETE", "/api/admin/devices/new", "", root); w.Code != http.StatusNotFound {
		t.Errorf("delete twice: %d", w.Code)
	}

	out := logs.String()
	for _, a := range []string{"device.create", "device.rename", "device.set_public", "samples.delete", "device.delete"} {
		if !strings.Contains(out, `msg="admin action" actor=root action=`+a) {
			t.Errorf("missing log for %s", a)
		}
	}
	if strings.Contains(out, created.Secret) {
		t.Error("secret logged")
	}
}

func TestAdminUserFlow(t *testing.T) {
	e := newEnv(t, false)
	var logs bytes.Buffer
	e.srv.log = slog.New(slog.NewTextHandler(&logs, nil))
	root := e.loginAs("root", true)
	alice := e.login()

	// Last admin guard.
	if w := e.admin("PATCH", "/api/admin/users/root", `{"admin":false}`, root); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "last_admin") {
		t.Errorf("demote last admin: %d %s", w.Code, w.Body)
	}
	if w := e.admin("DELETE", "/api/admin/users/root", "", root); w.Code != http.StatusConflict {
		t.Errorf("delete last admin: %d", w.Code)
	}
	if w := e.admin("PATCH", "/api/admin/users/nope", `{"admin":false}`, root); w.Code != http.StatusNotFound {
		t.Errorf("patch unknown user: %d", w.Code)
	}
	if w := e.admin("PATCH", "/api/admin/users/alice", `{}`, root); w.Code != http.StatusBadRequest {
		t.Errorf("patch without admin: %d", w.Code)
	}

	if w := e.admin("POST", "/api/admin/users", `{"username":"X"}`, root); w.Code != http.StatusBadRequest {
		t.Errorf("bad username: %d", w.Code)
	}
	if w := e.admin("POST", "/api/admin/users", `{"username":"alice"}`, root); w.Code != http.StatusConflict {
		t.Errorf("duplicate user: %d", w.Code)
	}
	w := e.admin("POST", "/api/admin/users", `{"username":"Bob","admin":true}`, root)
	bob := decode[passwordJSON](t, w)
	if w.Code != http.StatusCreated || bob.Username != "bob" || len(bob.Password) < 12 {
		t.Fatalf("create user: %d %+v", w.Code, bob)
	}
	if c := sessionFrom(e.loginReq("bob", bob.Password, true)); c == nil {
		t.Fatal("new user cannot log in")
	}

	reset := decode[passwordJSON](t, e.admin("POST", "/api/admin/users/bob/reset-password", "", root))
	if reset.Password == bob.Password || sessionFrom(e.loginReq("bob", reset.Password, true)) == nil {
		t.Fatal("reset password failed")
	}
	if w := e.admin("POST", "/api/admin/users/nope/reset-password", "", root); w.Code != http.StatusNotFound {
		t.Errorf("reset unknown: %d", w.Code)
	}

	if out := decode[map[string]int64](t, e.admin("POST", "/api/admin/users/alice/logout", "", root)); out["deleted"] != 1 {
		t.Errorf("logout = %v", out)
	}
	if w := e.admin("GET", "/api/me", "", alice); w.Code != http.StatusUnauthorized {
		t.Errorf("alice still logged in: %d", w.Code)
	}
	if w := e.admin("POST", "/api/admin/users/nope/logout", "", root); w.Code != http.StatusNotFound {
		t.Errorf("logout unknown: %d", w.Code)
	}

	// With bob as a second admin, root may step down; bob is then the last admin.
	if w := e.admin("PATCH", "/api/admin/users/root", `{"admin":false}`, root); w.Code != http.StatusOK {
		t.Fatalf("demote with second admin: %d %s", w.Code, w.Body)
	}
	bobCookie := sessionFrom(e.loginReq("bob", reset.Password, true)).Value
	if w := e.admin("DELETE", "/api/admin/users/bob", "", bobCookie); w.Code != http.StatusConflict {
		t.Errorf("delete self as last admin: %d", w.Code)
	}
	if w := e.admin("DELETE", "/api/admin/users/root", "", bobCookie); w.Code != http.StatusNoContent {
		t.Errorf("delete user: %d", w.Code)
	}
	users := decode[[]userJSON](t, e.admin("GET", "/api/admin/users", "", bobCookie))
	if len(users) != 2 || users[0].Username != "alice" || users[0].Admin || users[1].Username != "bob" || !users[1].Admin {
		t.Fatalf("users = %+v", users)
	}

	out := logs.String()
	for _, a := range []string{"user.create", "user.reset_password", "user.logout_all", "user.set_admin", "user.delete"} {
		if !strings.Contains(out, "action="+a) {
			t.Errorf("missing log for %s", a)
		}
	}
	if strings.Contains(out, bob.Password) || strings.Contains(out, reset.Password) {
		t.Error("password logged")
	}
}

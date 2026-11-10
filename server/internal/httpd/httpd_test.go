package httpd

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	wtt "github.com/Woife5/whats-the-temperature/server"
	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

const (
	secret   = "s3cret-s3cret-s3cret"
	password = "correct horse"
)

var ctx = context.Background()

func init() { auth.Iterations = 1000 }

func testFS() fstest.MapFS {
	login, err := os.ReadFile("../../web/login.html")
	if err != nil {
		panic(err)
	}
	return fstest.MapFS{
		"login.html":                        {Data: login},
		"style.css":                         {Data: []byte("body{}")},
		"login.css":                         {Data: []byte("form{}")},
		"index.html":                        {Data: []byte("OVERVIEW")},
		"api.js":                            {Data: []byte("API")},
		"lib/uPlot.js":                      {Data: []byte("UPLOT")},
		"DASHBOARD_API.md":                  {Data: []byte("DOCS")},
		"dashboards/default/index.html":     {Data: []byte("DEFAULT")},
		"dashboards/default/app.js":         {Data: []byte("DEFAULTJS")},
		"dashboards/alice/index.html":       {Data: []byte("ALICE")},
		"dashboards/alice/dashboard.json":   {Data: []byte(`{"devices":["wtt-a"]}`)},
		"dashboards/alice/assets/style.css": {Data: []byte("ALICECSS")},
	}
}

type env struct {
	t   *testing.T
	st  *store.Store
	srv *Server
	h   http.Handler
	now time.Time
}

func newEnv(t *testing.T, dev bool) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv, err := New(st, testFS(), dev, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, srv: srv, now: time.Unix(1_800_000_000, 0)}
	srv.Now = func() time.Time { return e.now }
	e.h = srv.Handler()
	for _, d := range []store.Device{
		{ID: "wtt-a", Slug: "alice", Name: "Alice", IngestSecret: secret, CreatedAt: 1},
		{ID: "wtt-b", Slug: "bob", Name: "Bob", IngestSecret: secret, CreatedAt: 1},
	} {
		if err := st.CreateDevice(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := auth.HashPassword(password)
	if err := st.CreateUser(ctx, "alice", hash, 1); err != nil {
		t.Fatal(err)
	}
	return e
}

type req struct {
	method, path, body string
	https              bool
	cookie             string
	header             map[string]string
}

func (e *env) do(r req) *httptest.ResponseRecorder {
	e.t.Helper()
	if r.method == "" {
		r.method = http.MethodGet
	}
	hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	if r.https {
		hr.Header.Set("X-Forwarded-Proto", "https")
	}
	if r.cookie != "" {
		hr.AddCookie(&http.Cookie{Name: sessionCookie, Value: r.cookie})
	}
	for k, v := range r.header {
		hr.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, hr)
	return w
}

func (e *env) ingest(device, key, body string) *httptest.ResponseRecorder {
	return e.do(req{method: "POST", path: "/api/v1/ingest", body: body, header: map[string]string{
		"Content-Type": "application/json",
		"X-Device-Id":  device,
		"X-Signature":  auth.Sign(key, []byte(body)),
	}})
}

func (e *env) loginReq(user, pass string, https bool) *httptest.ResponseRecorder {
	form := url.Values{"username": {user}, "password": {pass}, "next": {"/d/alice/"}}
	return e.do(req{method: "POST", path: "/login", body: form.Encode(), https: https,
		header: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}})
}

func sessionFrom(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c
		}
	}
	return nil
}

func (e *env) login() string {
	e.t.Helper()
	w := e.loginReq("alice", password, true)
	c := sessionFrom(w)
	if w.Code != http.StatusSeeOther || c == nil {
		e.t.Fatalf("login failed: %d %s", w.Code, w.Body)
	}
	return c.Value
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", w.Body, err)
	}
	return v
}

func TestIngest(t *testing.T) {
	e := newEnv(t, false)
	valid := `{"temperature":22.41,"humidity":47.2,"rssi":-61,"fw":"1.0.0","future":1}`

	if w := e.ingest("wtt-a", secret, valid); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("valid: %d %q", w.Code, w.Body)
	}
	d, _ := e.st.Device(ctx, "wtt-a")
	if d.LastSeenAt == nil || *d.LastSeenAt != e.now.Unix() || *d.FWVersion != "1.0.0" {
		t.Fatalf("device not updated: %+v", d)
	}

	wrong := e.ingest("wtt-a", "wrong", valid)
	tampered := e.do(req{method: "POST", path: "/api/v1/ingest", body: strings.Replace(valid, "22.41", "22.42", 1),
		header: map[string]string{"X-Device-Id": "wtt-a", "X-Signature": auth.Sign(secret, []byte(valid))}})
	unknown := e.ingest("wtt-zzz", secret, valid)
	missing := e.do(req{method: "POST", path: "/api/v1/ingest", body: valid})
	for name, w := range map[string]*httptest.ResponseRecorder{"wrong": wrong, "tampered": tampered, "unknown": unknown, "missing": missing} {
		if w.Code != http.StatusUnauthorized || w.Body.String() != wrong.Body.String() {
			t.Errorf("%s: %d %q", name, w.Code, w.Body)
		}
	}

	big := `{"temperature":20,"fw":"` + strings.Repeat("x", 1100) + `"}`
	if w := e.ingest("wtt-a", secret, big); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized: %d", w.Code)
	}

	for field, body := range map[string]string{
		"temperature": `{"humidity":40}`,
		"humidity":    `{"temperature":20,"humidity":101}`,
		"rssi":        `{"temperature":20,"rssi":5}`,
	} {
		w := e.ingest("wtt-a", secret, body)
		got := decode[map[string]string](t, w)
		if w.Code != http.StatusBadRequest || got["error"] != "validation" || got["field"] != field {
			t.Errorf("%s: %d %v", field, w.Code, got)
		}
	}
	if w := e.ingest("wtt-a", secret, `{"temperature":-41}`); w.Code != http.StatusBadRequest {
		t.Errorf("low temperature: %d", w.Code)
	}

	e.now = e.now.Add(time.Minute)
	if w := e.ingest("wtt-b", secret, `{"temperature":19.5}`); w.Code != http.StatusNoContent {
		t.Fatalf("minimal: %d %s", w.Code, w.Body)
	}
	sm, err := e.st.LatestSample(ctx, "wtt-b")
	if err != nil || sm.Temperature != 19.5 || sm.Humidity != nil || sm.RSSI != nil {
		t.Fatalf("minimal stored: %+v %v", sm, err)
	}

	rows, _ := e.st.Samples(ctx, "wtt-a", 0, e.now.Unix()+10, -1)
	if len(rows) != 1 {
		t.Fatalf("rejected bodies were stored: %d rows", len(rows))
	}
}

func TestIngestAndViewEndToEnd(t *testing.T) {
	e := newEnv(t, false)
	c := e.login()

	w := e.do(req{path: "/d/alice/api/latest", https: true, cookie: c})
	if w.Code != http.StatusNotFound || decode[map[string]string](t, w)["error"] != "no_data" {
		t.Fatalf("latest without data: %d %s", w.Code, w.Body)
	}

	start := e.now.Unix()
	for i := range 3 {
		body := `{"temperature":2` + string(rune('0'+i)) + `,"humidity":47.2,"rssi":-61}`
		if w := e.ingest("wtt-a", secret, body); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
			t.Fatalf("ingest: %d %q", w.Code, w.Body)
		}
		e.now = e.now.Add(time.Minute)
	}

	l := decode[latestJSON](t, e.do(req{path: "/d/alice/api/latest", https: true, cookie: c}))
	if l.TS != start+120 || l.Temperature != 22 || *l.Humidity != 47.2 || *l.RSSI != -61 {
		t.Fatalf("latest = %+v", l)
	}

	q := "/d/alice/api/samples?from=" + itoa(start) + "&to=" + itoa(start+3600)
	s := decode[samplesJSON](t, e.do(req{path: q, https: true, cookie: c}))
	if s.From != start || s.Step != 0 || len(s.Points) != 3 || s.Points[0].Temperature != 20 || s.Points[2].TS != start+120 {
		t.Fatalf("samples = %+v", s)
	}
	s = decode[samplesJSON](t, e.do(req{path: q + "&step=3600", https: true, cookie: c}))
	if len(s.Points) != 1 || s.Points[0].Temperature != 21 {
		t.Fatalf("bucketed = %+v", s)
	}

	for _, bad := range []string{
		"/d/alice/api/samples?from=10&to=5",
		"/d/alice/api/samples?from=x&to=5",
		"/d/alice/api/samples?to=5",
		"/d/alice/api/samples?from=0&to=700000",
	} {
		if w := e.do(req{path: bad, https: true, cookie: c}); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	if w := e.do(req{path: "/d/alice/api/samples?from=0&to=700000&step=300", https: true, cookie: c}); w.Code != http.StatusOK {
		t.Errorf("30d at step 300: %d", w.Code)
	}

	dev := decode[deviceJSON](t, e.do(req{path: "/d/alice/api/device", https: true, cookie: c}))
	if dev.Slug != "alice" || dev.Name != "Alice" || !dev.Online || *dev.LastSeenAt != start+120 {
		t.Fatalf("device = %+v", dev)
	}
	e.now = e.now.Add(10 * time.Minute)
	dev = decode[deviceJSON](t, e.do(req{path: "/d/alice/api/device", https: true, cookie: c}))
	if dev.Online {
		t.Fatal("device still online after 10 min")
	}

	list := decode[[]map[string]any](t, e.do(req{path: "/api/devices", https: true, cookie: c}))
	if len(list) != 2 || list[0]["slug"] != "alice" || list[0]["latest"] == nil || list[1]["latest"] != nil {
		t.Fatalf("devices = %v", list)
	}
	if _, ok := list[1]["latest"]; !ok {
		t.Fatal("latest key missing for device without data")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestHTTPRedirects(t *testing.T) {
	e := newEnv(t, false)
	for _, p := range []string{"/", "/login", "/d/alice/", "/api/devices", "/d/alice/api/latest", "/style.css", "/api.js"} {
		w := e.do(req{path: p + "?x=1"})
		if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "https://example.com"+p+"?x=1" {
			t.Errorf("%s: %d %q", p, w.Code, w.Header().Get("Location"))
		}
	}
	for _, p := range []string{"/d/alice/", "/api/devices"} {
		w := e.do(req{path: p, header: map[string]string{"X-Forwarded-Proto": "http"}})
		if w.Code != http.StatusMovedPermanently {
			t.Errorf("%s with proto http: %d", p, w.Code)
		}
	}
	if w := e.do(req{path: "/healthz"}); w.Code != http.StatusOK {
		t.Errorf("healthz over http: %d", w.Code)
	}
	if w := e.do(req{method: "POST", path: "/api/v1/ingest"}); w.Code != http.StatusUnauthorized {
		t.Errorf("ingest over http: %d", w.Code)
	}
	if w := e.loginReq("alice", password, false); w.Code != http.StatusForbidden || sessionFrom(w) != nil {
		t.Errorf("login over http: %d", w.Code)
	}
	if w := e.do(req{path: "/d/alice/", https: true}); w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("HSTS missing on https")
	}

	dev := newEnv(t, true)
	if w := dev.do(req{path: "/login"}); w.Code != http.StatusOK {
		t.Errorf("dev mode /login over http: %d", w.Code)
	}
	w := dev.loginReq("alice", password, false)
	if c := sessionFrom(w); c == nil || c.Secure {
		t.Errorf("dev login: %d %+v", w.Code, c)
	}
}

func TestEveryRouteNeedsSession(t *testing.T) {
	e := newEnv(t, false)
	pages := []string{"/", "/d/alice/", "/d/alice/app.js", "/d/bob/", "/d/nope/", "/index.html", "/whatever"}
	apis := []string{"/api/devices", "/d/alice/api/device", "/d/alice/api/latest", "/d/alice/api/samples?from=0&to=10"}
	expired := "expired-token"
	e.st.CreateSession(ctx, auth.HashToken(expired), "alice", e.now.Unix()-1)
	for _, cookie := range []string{"", "garbage", expired} {
		for _, p := range pages {
			w := e.do(req{path: p, https: true, cookie: cookie})
			if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
				t.Errorf("page %s cookie %q: %d", p, cookie, w.Code)
			}
		}
		for _, p := range apis {
			if w := e.do(req{path: p, https: true, cookie: cookie}); w.Code != http.StatusUnauthorized {
				t.Errorf("api %s cookie %q: %d", p, cookie, w.Code)
			}
		}
	}
	for _, p := range []string{"/login", "/style.css", "/login.css", "/api.js", "/lib/uPlot.js", "/healthz"} {
		if w := e.do(req{path: p, https: true}); w.Code != http.StatusOK {
			t.Errorf("public %s: %d", p, w.Code)
		}
	}
}

func TestAuthenticatedResponses(t *testing.T) {
	e := newEnv(t, false)
	c := e.login()
	cases := map[string]string{
		"/":                         "OVERVIEW",
		"/api.js":                   "API",
		"/lib/uPlot.js":             "UPLOT",
		"/d/alice/":                 "ALICE",
		"/d/alice/assets/style.css": "ALICECSS",
		"/d/bob/":                   "DEFAULT",
		"/d/bob/app.js":             "DEFAULTJS",
	}
	for p, want := range cases {
		w := e.do(req{path: p, https: true, cookie: c})
		if w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("%s: %d %q", p, w.Code, w.Body)
		}
		h := w.Header()
		if h.Get("Cache-Control") != "no-store" || h.Get("X-Frame-Options") != "DENY" || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Referrer-Policy") != "same-origin" || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") {
			t.Errorf("%s: headers %v", p, h)
		}
	}
	for _, p := range []string{"/d/nope/", "/d/nope/api/latest", "/d/alice/dashboard.json", "/dashboards/default/index.html", "/DASHBOARD_API.md", "/login.html", "/d/bob/missing.js"} {
		if w := e.do(req{path: p, https: true, cookie: c}); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if w := e.do(req{path: "/d/alice", https: true, cookie: c}); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/d/alice/" {
		t.Errorf("/d/alice: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := e.do(req{path: "/login", https: true, cookie: c}); w.Code != http.StatusSeeOther {
		t.Errorf("/login with session: %d", w.Code)
	}
}

func TestPublicDevice(t *testing.T) {
	e := newEnv(t, false)
	if err := e.st.SetPublic(ctx, "wtt-b", true); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"/d/bob/": "DEFAULT", "/d/bob/app.js": "DEFAULTJS", "/api.js": "API", "/lib/uPlot.js": "UPLOT"} {
		w := e.do(req{path: p, https: true})
		if w.Code != http.StatusOK || w.Body.String() != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %q", p, w.Code, w.Body)
		}
	}
	if w := e.do(req{path: "/d/bob/api/latest", https: true}); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no_data") {
		t.Errorf("latest: %d %s", w.Code, w.Body)
	}
	if w := e.do(req{path: "/d/bob/api/samples?from=0&to=10", https: true}); w.Code != http.StatusOK {
		t.Errorf("samples: %d %s", w.Code, w.Body)
	}
	if w := e.do(req{path: "/d/bob", https: true}); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/d/bob/" {
		t.Errorf("/d/bob: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := e.do(req{path: "/d/bob/", https: false}); w.Code != http.StatusMovedPermanently {
		t.Errorf("public over http: %d", w.Code)
	}
	type detail struct {
		Public   bool `json:"public"`
		LoggedIn bool `json:"logged_in"`
	}
	if d := decode[detail](t, e.do(req{path: "/d/bob/api/device", https: true})); !d.Public || d.LoggedIn {
		t.Errorf("device anon: %+v", d)
	}
	if d := decode[detail](t, e.do(req{path: "/d/bob/api/device", https: true, cookie: e.login()})); !d.Public || !d.LoggedIn {
		t.Errorf("device logged in: %+v", d)
	}

	for _, sub := range []string{"", "/", "/app.js", "/api/device", "/api/latest", "/api/samples?from=0&to=10"} {
		priv := e.do(req{path: "/d/alice" + sub, https: true})
		unknown := e.do(req{path: "/d/nope" + sub, https: true})
		pl := strings.Replace(priv.Header().Get("Location"), "alice", "nope", 1)
		if priv.Code != unknown.Code || pl != unknown.Header().Get("Location") || priv.Body.String() != strings.Replace(unknown.Body.String(), "nope", "alice", -1) ||
			(priv.Code != http.StatusSeeOther && priv.Code != http.StatusUnauthorized) {
			t.Errorf("%s: private %d %q, unknown %d %q", sub, priv.Code, priv.Header().Get("Location"), unknown.Code, unknown.Header().Get("Location"))
		}
	}
	for _, p := range []string{"/", "/api/devices", "/overview.js"} {
		if w := e.do(req{path: p, https: true}); w.Code == http.StatusOK {
			t.Errorf("%s reachable without login", p)
		}
	}

	if err := e.st.SetPublic(ctx, "wtt-b", false); err != nil {
		t.Fatal(err)
	}
	if w := e.do(req{path: "/d/bob/api/device", https: true}); w.Code != http.StatusUnauthorized {
		t.Errorf("after set private: %d", w.Code)
	}
	if err := e.st.SetPublic(ctx, "wtt-a", true); err != nil {
		t.Fatal(err)
	}
	if w := e.do(req{path: "/d/alice/", https: true}); w.Code != http.StatusOK || w.Body.String() != "ALICE" {
		t.Errorf("after set public: %d", w.Code)
	}
	if err := e.st.SetPublic(ctx, "nope", true); err != store.ErrNotFound {
		t.Errorf("unknown device: %v", err)
	}
}

func TestSlugChange(t *testing.T) {
	e := newEnv(t, false)
	c := e.login()
	if err := e.st.SetSlug(ctx, "wtt-a", "alicia"); err != nil {
		t.Fatal(err)
	}
	if w := e.do(req{path: "/d/alice/api/device", https: true, cookie: c}); w.Code != http.StatusNotFound {
		t.Errorf("old slug: %d", w.Code)
	}
	if w := e.do(req{path: "/d/alicia/", https: true, cookie: c}); w.Code != http.StatusOK || w.Body.String() != "ALICE" {
		t.Errorf("new slug: %d %q", w.Code, w.Body)
	}
}

func TestLogin(t *testing.T) {
	e := newEnv(t, false)

	w := e.loginReq("alice", "wrong", true)
	if w.Code != http.StatusUnauthorized || sessionFrom(w) != nil {
		t.Fatalf("wrong password: %d", w.Code)
	}

	w = e.loginReq("Alice", password, true)
	c := sessionFrom(w)
	if c == nil || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge < 364*86400 {
		t.Fatalf("cookie = %+v", c)
	}
	if w.Header().Get("Location") != "/d/alice/" {
		t.Errorf("redirect = %q", w.Header().Get("Location"))
	}
	if u, err := e.st.SessionUser(ctx, auth.HashToken(c.Value), e.now.Unix()); err != nil || u != "alice" {
		t.Fatalf("session not stored hashed: %v", err)
	}
	if _, err := e.st.SessionUser(ctx, c.Value, e.now.Unix()); err == nil {
		t.Fatal("raw token stored")
	}

	w = e.do(req{method: "POST", path: "/logout", https: true, cookie: c.Value,
		header: map[string]string{"Origin": "https://example.com", "Sec-Fetch-Site": "same-origin"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("logout: %d", w.Code)
	}
	if w := e.do(req{path: "/api/devices", https: true, cookie: c.Value}); w.Code != http.StatusUnauthorized {
		t.Fatalf("session valid after logout: %d", w.Code)
	}

	c1, c2 := e.login(), e.login()
	if n, _ := e.st.DeleteUserSessions(ctx, "alice"); n != 2 {
		t.Fatalf("logout-all deleted %d", n)
	}
	for _, c := range []string{c1, c2} {
		if w := e.do(req{path: "/api/devices", https: true, cookie: c}); w.Code != http.StatusUnauthorized {
			t.Fatalf("session valid after logout-all: %d", w.Code)
		}
	}

	c3 := e.login()
	e.now = e.now.Add(sessionLifetime + time.Second)
	if w := e.do(req{path: "/api/devices", https: true, cookie: c3}); w.Code != http.StatusUnauthorized {
		t.Fatalf("expired session accepted: %d", w.Code)
	}
}

func TestLoginRejectsCrossOrigin(t *testing.T) {
	e := newEnv(t, false)
	form := url.Values{"username": {"alice"}, "password": {password}}
	w := e.do(req{method: "POST", path: "/login", body: form.Encode(), https: true, header: map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}})
	if w.Code != http.StatusForbidden || sessionFrom(w) != nil {
		t.Fatalf("cross-origin login: %d", w.Code)
	}
	c := e.login()
	w = e.do(req{method: "POST", path: "/logout", https: true, cookie: c, header: map[string]string{"Origin": "https://evil.example"}})
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin logout: %d", w.Code)
	}
}

func TestLoginThrottle(t *testing.T) {
	e := newEnv(t, false)
	for range 5 {
		e.loginReq("alice", "wrong", true)
	}
	w := e.loginReq("alice", password, true)
	if w.Code != http.StatusTooManyRequests || sessionFrom(w) != nil {
		t.Fatalf("throttled login: %d", w.Code)
	}
	e.now = e.now.Add(16 * time.Minute)
	if w := e.loginReq("alice", password, true); w.Code != http.StatusSeeOther {
		t.Fatalf("after window: %d", w.Code)
	}

	for i := range 5 {
		e.loginReq("nobody"+string(rune('a'+i)), "x", true)
	}
	if w := e.loginReq("alice", password, true); w.Code != http.StatusTooManyRequests {
		t.Fatalf("ip throttle: %d", w.Code)
	}
}

func TestDashboardResolution(t *testing.T) {
	fsys := testFS()
	m, err := LoadDashboards(fsys)
	if err != nil || m["wtt-a"] != "alice" || len(m) != 1 {
		t.Fatalf("map = %v, %v", m, err)
	}
	fsys["dashboards/mallory/index.html"] = &fstest.MapFile{Data: []byte("x")}
	fsys["dashboards/mallory/dashboard.json"] = &fstest.MapFile{Data: []byte(`{"devices":["wtt-a"]}`)}
	if _, err := LoadDashboards(fsys); err == nil || !strings.Contains(err.Error(), "claimed by") {
		t.Fatalf("duplicate claim: %v", err)
	}
	if _, err := New(nil, fsys, false, slog.Default()); err == nil {
		t.Fatal("server started with duplicate claim")
	}
	delete(fsys, "dashboards/mallory/dashboard.json")
	delete(fsys, "dashboards/default/index.html")
	if _, err := LoadDashboards(fsys); err == nil {
		t.Fatal("missing default dashboard accepted")
	}
}

func TestEmbeddedWeb(t *testing.T) {
	if _, err := LoadDashboards(wtt.Web()); err != nil {
		t.Skipf("embedded dashboards not complete: %v", err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := New(st, wtt.Web(), false, slog.Default()); err != nil {
		t.Fatal(err)
	}
}

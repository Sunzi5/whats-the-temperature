package httpd

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

const (
	sessionCookie   = "wtt_session"
	sessionLifetime = 365 * 24 * time.Hour
	onlineWindow    = 180
	maxIngestBody   = 1024
)

type Server struct {
	store      *store.Store
	web        fs.FS
	dashboards map[string]bool // name -> public
	login      *template.Template
	dev        bool
	log        *slog.Logger

	Now          func() time.Time
	userThrottle *auth.Throttle
	ipThrottle   *auth.Throttle
}

// New builds the HTTP server. web is the frontend rooted at the web directory.
func New(st *store.Store, web fs.FS, dev bool, log *slog.Logger) (*Server, error) {
	if _, err := fs.Stat(web, "device/index.html"); err != nil {
		return nil, fmt.Errorf("device view: %w", err)
	}
	list, err := LoadDashboards(web)
	if err != nil {
		return nil, err
	}
	dashboards := map[string]bool{}
	for _, d := range list {
		dashboards[d.Name] = d.Public
	}
	login, err := template.ParseFS(web, "login.html")
	if err != nil {
		return nil, fmt.Errorf("login page: %w", err)
	}
	return &Server{
		store:        st,
		web:          web,
		dashboards:   dashboards,
		login:        login,
		dev:          dev,
		log:          log,
		Now:          time.Now,
		userThrottle: auth.NewThrottle(5, 15*time.Minute),
		ipThrottle:   auth.NewThrottle(5, 15*time.Minute),
	}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/v1/ingest", s.ingest)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /api/session", s.apiSession)
	for _, name := range publicFiles {
		mux.HandleFunc("GET /"+name, s.publicFile)
	}

	mux.Handle("GET /{$}", s.requireSession(http.HandlerFunc(s.overview)))
	mux.Handle("GET /api/me", s.requireSession(http.HandlerFunc(s.apiMe)))
	mux.Handle("GET /api/dashboards", s.requireSession(http.HandlerFunc(s.apiDashboards)))
	mux.Handle("GET /admin", s.requireAdmin(slashRedirect))
	mux.Handle("GET /admin/{path...}", s.requireAdmin(s.adminPage))
	mux.Handle("GET /api/admin/devices", s.requireAdmin(s.adminDevices))
	mux.Handle("POST /api/admin/devices", s.requireAdmin(s.adminCreateDevice))
	mux.Handle("PATCH /api/admin/devices/{id}", s.requireAdmin(s.adminPatchDevice))
	mux.Handle("DELETE /api/admin/devices/{id}", s.requireAdmin(s.adminDeleteDevice))
	mux.Handle("GET /api/admin/devices/{id}/samples", s.requireAdmin(s.adminSampleRange))
	mux.Handle("DELETE /api/admin/devices/{id}/samples", s.requireAdmin(s.adminDeleteSamples))
	mux.Handle("GET /api/admin/users", s.requireAdmin(s.adminUsers))
	mux.Handle("POST /api/admin/users", s.requireAdmin(s.adminCreateUser))
	mux.Handle("PATCH /api/admin/users/{username}", s.requireAdmin(s.adminPatchUser))
	mux.Handle("DELETE /api/admin/users/{username}", s.requireAdmin(s.adminDeleteUser))
	mux.Handle("POST /api/admin/users/{username}/reset-password", s.requireAdmin(s.adminResetPassword))
	mux.Handle("POST /api/admin/users/{username}/logout", s.requireAdmin(s.adminLogoutUser))
	mux.Handle("GET /api/devices/{id}", s.withDeviceAccess(s.apiDevice))
	mux.Handle("GET /api/devices/{id}/latest", s.withDeviceAccess(s.apiLatest))
	mux.Handle("GET /api/devices/{id}/samples", s.withDeviceAccess(s.apiSamples))
	mux.Handle("GET /device/{id}", s.withDeviceAccess(func(w http.ResponseWriter, r *http.Request, _ store.Device) { slashRedirect(w, r) }))
	mux.Handle("GET /device/{id}/{path...}", s.withDeviceAccess(s.deviceFile))
	mux.Handle("GET /d/{name}", s.withDashboardAccess(slashRedirect))
	mux.Handle("GET /d/{name}/{path...}", s.withDashboardAccess(s.dashboardFile))
	mux.Handle("GET /{path...}", s.requireSession(http.HandlerFunc(s.staticFile)))

	cop := http.NewCrossOriginProtection()
	return s.logRequests(s.securityHeaders(s.enforceHTTPS(cop.Handler(mux))))
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok\n"))
}

func (s *Server) isHTTPS(r *http.Request) bool {
	return r.Header.Get("X-Forwarded-Proto") == "https"
}

func plainHTTPAllowed(path string) bool {
	return path == "/api/v1/ingest" || path == "/healthz"
}

func (s *Server) enforceHTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.dev || s.isHTTPS(r) || plainHTTPAllowed(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/login" && r.Method == http.MethodPost {
			http.Error(w, "HTTPS required", http.StatusForbidden)
			return
		}
		http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		if !s.dev && s.isHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		s.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"proto", r.Header.Get("X-Forwarded-Proto"),
			"ip", clientIP(r),
		)
	})
}

// clientIP prefers X-Real-IP, which nginx-proxy sets to the connecting address.
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

package httpd

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

var dashboardRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

// publicMarker is the file that makes a dashboard public. It is never served.
const publicMarker = "PUBLIC"

type Dashboard struct {
	Name   string
	Public bool
}

// LoadDashboards returns all dashboard directories with an index.html, sorted by name.
// Directories with an invalid name are ignored.
func LoadDashboards(web fs.FS) ([]Dashboard, error) {
	files, err := fs.Glob(web, "dashboards/*/index.html")
	if err != nil {
		return nil, err
	}
	var out []Dashboard
	for _, f := range files {
		dir := path.Dir(f)
		name := path.Base(dir)
		if !dashboardRe.MatchString(name) {
			continue
		}
		_, err := fs.Stat(web, dir+"/"+publicMarker)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		out = append(out, Dashboard{Name: name, Public: err == nil})
	}
	return out, nil
}

func urlQueryEscape(s string) string { return url.QueryEscape(s) }

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	if name == "" || strings.HasSuffix(name, "/") {
		name += "index.html"
	}
	if !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	st, err := fs.Stat(s.web, name)
	if err == nil && st.IsDir() {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.log.Error("stat", "file", name, "err", err)
		}
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, s.web, name)
}

func (s *Server) publicFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.serveFile(w, r, strings.TrimPrefix(r.URL.Path, "/"))
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, r, "index.html")
}

func (s *Server) staticFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	top, _, _ := strings.Cut(name, "/")
	if name == "login.html" || top == "dashboards" || top == "device" || top == "admin" || strings.HasSuffix(name, ".md") {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, name)
}

func slashRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
}

func (s *Server) deviceFile(w http.ResponseWriter, r *http.Request, _ store.Device) {
	s.serveFile(w, r, "device/"+r.PathValue("path"))
}

// withDashboardAccess requires a session unless the dashboard is public.
// Without a session, unknown and private dashboards get the same response.
func (s *Server) withDashboardAccess(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessionUser(r)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			s.internalError(w, "session lookup", err)
			return
		}
		public, exists := s.dashboards[r.PathValue("name")]
		if err != nil && !public {
			unauthorized(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if !exists {
			http.NotFound(w, r)
			return
		}
		if err == nil {
			r = r.WithContext(context.WithValue(r.Context(), userKey, user))
		}
		h(w, r)
	})
}

func (s *Server) dashboardFile(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("path") == publicMarker {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, "dashboards/"+r.PathValue("name")+"/"+r.PathValue("path"))
}

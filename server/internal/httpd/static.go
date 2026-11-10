package httpd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

const defaultDashboard = "default"

type manifest struct {
	Devices []string `json:"devices"`
}

// LoadDashboards maps device ids to the dashboard directory claiming them.
func LoadDashboards(web fs.FS) (map[string]string, error) {
	if _, err := fs.Stat(web, path.Join("dashboards", defaultDashboard, "index.html")); err != nil {
		return nil, fmt.Errorf("default dashboard: %w", err)
	}
	files, err := fs.Glob(web, "dashboards/*/dashboard.json")
	if err != nil {
		return nil, err
	}
	claims := map[string]string{}
	for _, f := range files {
		dir := path.Base(path.Dir(f))
		b, err := fs.ReadFile(web, f)
		if err != nil {
			return nil, err
		}
		var m manifest
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if _, err := fs.Stat(web, path.Join("dashboards", dir, "index.html")); err != nil {
			return nil, fmt.Errorf("dashboard %q has no index.html", dir)
		}
		for _, id := range m.Devices {
			if prev, ok := claims[id]; ok {
				return nil, fmt.Errorf("device %q claimed by dashboards %q and %q", id, prev, dir)
			}
			claims[id] = dir
		}
	}
	return claims, nil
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
	if name == "login.html" || name == "dashboards" || strings.HasPrefix(name, "dashboards/") || strings.HasSuffix(name, ".md") {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, name)
}

func (s *Server) dashboardRedirect(w http.ResponseWriter, r *http.Request, _ store.Device) {
	http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
}

func (s *Server) dashboardDir(d store.Device) string {
	if dir, ok := s.dashboards[d.ID]; ok {
		return dir
	}
	return defaultDashboard
}

func (s *Server) dashboardFile(w http.ResponseWriter, r *http.Request, d store.Device) {
	name := r.PathValue("path")
	if name == "dashboard.json" {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, path.Join("dashboards", s.dashboardDir(d))+"/"+name)
}

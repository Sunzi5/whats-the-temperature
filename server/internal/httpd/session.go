package httpd

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

// publicFiles are served without a session (login page and public page assets).
var publicFiles = []string{"style.css", "login.css", "api.js", "lib/{path...}"}

type ctxKey int

const userKey ctxKey = iota

func isAPI(path string) bool { return strings.HasPrefix(path, "/api/") }

func (s *Server) sessionUser(r *http.Request) (string, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", store.ErrNotFound
	}
	return s.store.SessionUser(r.Context(), auth.HashToken(c.Value), s.Now().Unix())
}

func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessionUser(r)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.log.Error("session lookup", "err", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			unauthorized(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
	})
}

func unauthorized(w http.ResponseWriter, r *http.Request) {
	if isAPI(r.URL.Path) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	http.Redirect(w, r, "/login?next="+urlQueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
}

func (s *Server) apiSession(w http.ResponseWriter, r *http.Request) {
	_, err := s.sessionUser(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, "session lookup", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]bool{"logged_in": err == nil})
}

func loggedIn(r *http.Request) bool {
	_, ok := r.Context().Value(userKey).(string)
	return ok
}

func (s *Server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   !s.dev,
		SameSite: http.SameSiteLaxMode,
	})
}

type loginData struct {
	Error    string
	Username string
	Next     string
}

func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n") {
		return "/"
	}
	return next
}

func (s *Server) renderLogin(w http.ResponseWriter, status int, d loginData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := s.login.Execute(w, d); err != nil {
		s.log.Error("render login", "err", err)
	}
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if _, err := s.sessionUser(r); err == nil {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	s.renderLogin(w, http.StatusOK, loginData{Next: next})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	username := strings.ToLower(strings.TrimSpace(r.PostForm.Get("username")))
	password := r.PostForm.Get("password")
	next := safeNext(r.PostForm.Get("next"))
	data := loginData{Username: username, Next: next}

	now := s.Now()
	ip := clientIP(r)
	if s.userThrottle.Blocked(username, now) || s.ipThrottle.Blocked(ip, now) {
		s.log.Warn("login throttled", "user", username, "ip", ip)
		data.Error = "Too many failed attempts. Try again in 15 minutes."
		s.renderLogin(w, http.StatusTooManyRequests, data)
		return
	}

	ok := false
	hash, err := s.store.PasswordHash(r.Context(), username)
	switch {
	case err == nil:
		ok, err = auth.CheckPassword(hash, password)
		if err != nil {
			s.log.Error("check password", "user", username, "err", err)
		}
	case errors.Is(err, store.ErrNotFound):
		auth.BurnPasswordCheck(password)
	default:
		s.log.Error("login lookup", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !ok {
		s.userThrottle.Fail(username, now)
		s.ipThrottle.Fail(ip, now)
		s.log.Warn("login failed", "user", username, "ip", ip)
		data.Error = "Wrong username or password."
		s.renderLogin(w, http.StatusUnauthorized, data)
		return
	}
	s.userThrottle.Reset(username)

	token := auth.NewSessionToken()
	expires := now.Add(sessionLifetime)
	if err := s.store.CreateSession(r.Context(), auth.HashToken(token), username, expires.Unix()); err != nil {
		s.log.Error("create session", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.setSessionCookie(w, token, int(sessionLifetime/time.Second))
	s.log.Info("login", "user", username, "ip", ip)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.store.DeleteSession(r.Context(), auth.HashToken(c.Value)); err != nil {
			s.log.Error("delete session", "err", err)
		}
	}
	s.setSessionCookie(w, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

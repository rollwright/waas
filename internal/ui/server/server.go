// Package server is the WaaS UI's HTTP server: pipelines record
// deliveries with POST to api.Record, a path of its own that nothing reads,
// so it can be exposed without the guard in front of reading; the frontend
// reads them back, signed in when Login is set, and everything else is the
// frontend itself.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/metrics"
	"github.com/rollwright/waas/internal/ui/api"
	"github.com/rollwright/waas/internal/ui/auth"
	"github.com/rollwright/waas/internal/ui/login"
	"github.com/rollwright/waas/internal/ui/store"
)

// Server serves the UI.
type Server struct {
	Store store.Store
	// Auth decides who may record deliveries.
	Auth auth.Authenticator
	// Login, when set, signs people in to read: the deliveries are served
	// only with a session. Nil leaves reading open, or to a guard in front.
	Login *login.Login
	// Web is the frontend: index.html and its assets.
	Web fs.FS
	Log *slog.Logger
	// Now is the time; nil is time.Now.
	Now func() time.Time
}

// read guards h with Login, when set.
func (s *Server) read(h http.HandlerFunc) http.HandlerFunc {
	if s.Login == nil {
		return h
	}
	return s.Login.Guard(h)
}

// me is who reads: without Login, anyone; else the signed-in user, or the
// providers to sign in with.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	if s.Login == nil {
		writeJSON(w, http.StatusOK, map[string]any{"login": false})
		return
	}
	if se, ok := s.Login.Session(r); ok {
		writeJSON(w, http.StatusOK, map[string]any{"login": true, "user": se.User, "provider": se.Provider})
		return
	}
	writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in to read", "login": true, "providers": s.Login.Providers()})
}

// Statuses are the statuses a delivery can be recorded with.
var Statuses = []string{"success", "failure", "cancelled"}

const (
	// maxBody is the largest delivery accepted, in bytes.
	maxBody = 64 << 10
	// defaultLimit and maxLimit bound how many deliveries a list holds.
	defaultLimit, maxLimit = 500, 5000
)

// Handler is the server's routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+api.Record, s.record)
	mux.HandleFunc("GET "+api.Deliveries, s.read(s.list))
	mux.HandleFunc("GET "+api.Summary, s.read(s.summary))
	mux.HandleFunc("GET "+api.Current, s.read(s.current))
	mux.HandleFunc("GET "+api.Me, s.me)
	if s.Login != nil {
		s.Login.Register(mux, s.Log)
	}
	mux.HandleFunc(api.Prefix, func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "no such API")
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /readyz", s.ready)
	mux.Handle("/", s.frontend())
	return mux
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// record stores a delivery a pipeline sent.
func (s *Server) record(w http.ResponseWriter, r *http.Request) {
	id, err := s.Auth.Authenticate(r)
	if err != nil {
		s.Log.Warn("refused a delivery", "from", r.RemoteAddr, "error", err)
		msg := "unauthorized"
		if errors.Is(err, auth.ErrNoCredentials) {
			msg = err.Error()
		}
		writeError(w, http.StatusUnauthorized, msg)
		return
	}
	var d metrics.Delivery
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&d); err != nil {
		writeError(w, http.StatusBadRequest, "the body is not a delivery: "+err.Error())
		return
	}
	rec := store.Record{Delivery: d, WrittenBy: id.Name}
	if rec.At, err = s.at(d.Timestamp); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := check(d); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err = s.Store.Add(r.Context(), rec)
	if err != nil {
		s.Log.Error("storing a delivery", "error", err)
		writeError(w, http.StatusInternalServerError, "the delivery could not be stored")
		return
	}
	s.Log.Info("recorded", "service", d.Service, "environment", d.Environment, "status", d.Status, "by", id.Name)
	writeJSON(w, http.StatusCreated, rec)
}

// check reports what a delivery is missing.
func check(d metrics.Delivery) error {
	var errs []error
	if d.Environment == "" {
		errs = append(errs, errors.New("environment is required"))
	}
	if d.Service == "" {
		errs = append(errs, errors.New("service is required"))
	}
	if !slices.Contains(Statuses, d.Status) {
		errs = append(errs, fmt.Errorf("status is one of %s, not %q", strings.Join(Statuses, ", "), d.Status))
	}
	if d.Duration < 0 {
		errs = append(errs, errors.New("duration_seconds can't be negative"))
	}
	return errors.Join(errs...)
}

// at is when a delivery happened: its timestamp (metrics.Stamp's form,
// or RFC 3339), or now without one.
func (s *Server) at(stamp string) (time.Time, error) {
	if stamp == "" {
		return s.now().UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999", time.RFC3339Nano} {
		if t, err := time.Parse(layout, stamp); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("timestamp %q is not a time", stamp)
}

// list is the deliveries the query matches, newest first.
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	f, err := s.filter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	f.Limit = defaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit is a positive number")
			return
		}
		f.Limit = min(n, maxLimit)
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset is a number, 0 or more")
			return
		}
		f.Offset = n
	}
	recs, err := s.Store.List(r.Context(), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orEmpty(recs))
}

// summary is the numbers for the deliveries the query matches.
func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	f, err := s.filter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	recs, err := s.Store.List(r.Context(), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, Summarize(recs))
}

// current is what each environment runs.
func (s *Server) current(w http.ResponseWriter, r *http.Request) {
	recs, err := s.Store.Current(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orEmpty(recs))
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Ping(r.Context()); err != nil {
		s.Log.Warn("not ready", "error", err)
		writeError(w, http.StatusServiceUnavailable, "the database can't be reached")
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

// filter is the query's environment, service, status and since: 24h, 7d,
// 30d, any Go duration, or all; default 30d.
func (s *Server) filter(r *http.Request) (store.Filter, error) {
	q := r.URL.Query()
	f := store.Filter{Environment: q.Get("environment"), Service: q.Get("service"), Status: q.Get("status")}
	since := q.Get("since")
	if since == "" {
		since = "30d"
	}
	if since != "all" {
		d, err := parseSince(since)
		if err != nil {
			return f, err
		}
		f.Since = s.now().Add(-d)
	}
	return f, nil
}

// parseSince is a Go duration, or a number of days: 7d.
func parseSince(v string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(v, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	} else if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d, nil
	}
	return 0, fmt.Errorf("since is a duration (24h, 7d) or all, not %q", v)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.Log.Error("reading deliveries", "error", err)
	writeError(w, http.StatusInternalServerError, "deliveries could not be read")
}

// frontend serves Web; a path that isn't a file is the app's own route,
// so it gets index.html.
func (s *Server) frontend() http.Handler {
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" {
			if info, err := fs.Stat(s.Web, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					// Built assets carry their hash in their name.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(s.Web, "index.html")
		if err != nil {
			http.Error(w, "The frontend is not built: run make ui.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// orEmpty is recs, or an empty list rather than null.
func orEmpty(recs []store.Record) []store.Record {
	if recs == nil {
		return []store.Record{}
	}
	return recs
}

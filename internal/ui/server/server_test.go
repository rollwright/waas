package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rollwright/waas/internal/metrics"
	"github.com/rollwright/waas/internal/ui/api"
	"github.com/rollwright/waas/internal/ui/auth"
	"github.com/rollwright/waas/internal/ui/login"
	"github.com/rollwright/waas/internal/ui/store"
)

var now = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// tokenAuth accepts the bearer "good" as key:ci.
type tokenAuth struct{}

var _ auth.Authenticator = tokenAuth{}

func (tokenAuth) Authenticate(r *http.Request) (auth.Identity, error) {
	switch r.Header.Get("Authorization") {
	case "Bearer good":
		return auth.Identity{Name: "key:ci"}, nil
	case "":
		return auth.Identity{}, auth.ErrNoCredentials
	}
	return auth.Identity{}, errors.New("the token's repository_owner is \"evil\", not one of acme")
}

func newServer(t *testing.T, st store.Store, web fstest.MapFS) *httptest.Server {
	t.Helper()
	return serve(t, &Server{Store: st, Web: web})
}

// serve serves s, with tokenAuth, a quiet log and a fixed time.
func serve(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	if s.Store == nil {
		s.Store = &store.Memory{}
	}
	s.Auth, s.Log, s.Now = tokenAuth{}, slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now }
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, method, url, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func delivery(svc, env, status, stamp string) string {
	b, _ := json.Marshal(metrics.Delivery{Service: svc, Environment: env, Status: status, Timestamp: stamp,
		Duration: 60, ImageTag: "build-1-sha-abcdef0", Outcome: "built"})
	return string(b)
}

// What waas deliver sends is stored with who sent it, and read back.
func TestRecordAndRead(t *testing.T) {
	srv := newServer(t, nil, nil)
	code, body := do(t, "POST", srv.URL+api.Record, "good", delivery("api", "staging", "success", "2026-12-09T11:00:00.000000"))
	require.Equal(t, http.StatusCreated, code, body)
	var rec store.Record
	require.NoError(t, json.Unmarshal([]byte(body), &rec))
	assert.Equal(t, "key:ci", rec.WrittenBy)
	assert.Equal(t, time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC), rec.At)
	assert.Equal(t, "built", rec.Outcome)

	// No timestamp: now.
	code, _ = do(t, "POST", srv.URL+api.Record, "good", delivery("api", "production", "failure", ""))
	require.Equal(t, http.StatusCreated, code)

	code, body = do(t, "GET", srv.URL+api.Deliveries+"?environment=production", "", "")
	require.Equal(t, http.StatusOK, code)
	var list []store.Record
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	require.Len(t, list, 1)
	assert.Equal(t, now, list[0].At)

	code, body = do(t, "GET", srv.URL+api.Current, "", "")
	require.Equal(t, http.StatusOK, code)
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	require.Len(t, list, 1, "the failure isn't what production runs")
	assert.Equal(t, "staging", list[0].Environment)

	code, body = do(t, "GET", srv.URL+api.Summary+"?since=all", "", "")
	require.Equal(t, http.StatusOK, code)
	var sum Summary
	require.NoError(t, json.Unmarshal([]byte(body), &sum))
	assert.Equal(t, 2, sum.Total)
	assert.Equal(t, 0.5, sum.SuccessRate)
}

func TestRecord_Refused(t *testing.T) {
	srv := newServer(t, nil, nil)
	good := delivery("api", "staging", "success", "")
	for name, tc := range map[string]struct {
		token, body string
		code        int
		want        string
	}{
		"no credentials":   {"", good, 401, "no credentials"},
		"bad credentials":  {"bad", good, 401, `"unauthorized"`}, // the reason is logged, not told
		"not JSON":         {"good", "{", 400, "not a delivery"},
		"missing fields":   {"good", `{"status":"done"}`, 400, "environment is required"},
		"bad status":       {"good", delivery("a", "b", "done", ""), 400, "status is one of"},
		"bad timestamp":    {"good", delivery("a", "b", "success", "yesterday"), 400, "not a time"},
		"negative seconds": {"good", `{"service":"a","environment":"b","status":"success","duration_seconds":-1}`, 400, "negative"},
		"too big":          {"good", `{"commit_message":"` + strings.Repeat("x", maxBody) + `"}`, 400, "not a delivery"},
	} {
		t.Run(name, func(t *testing.T) {
			code, body := do(t, "POST", srv.URL+api.Record, tc.token, tc.body)
			assert.Equal(t, tc.code, code, body)
			assert.Contains(t, body, tc.want)
			assert.NotContains(t, body, "evil")
		})
	}
	_, body := do(t, "GET", srv.URL+api.Deliveries+"?since=all", "", "")
	assert.Equal(t, "[]\n", body, "nothing stored")
}

func TestList_Query(t *testing.T) {
	st := &store.Memory{}
	for i, ago := range []time.Duration{time.Hour, 2 * 24 * time.Hour, 40 * 24 * time.Hour} {
		_, _ = st.Add(context.Background(), store.Record{At: now.Add(-ago),
			Delivery: metrics.Delivery{Service: "api", Environment: "staging", Status: "success", RunID: string(rune('a' + i))}})
	}
	srv := newServer(t, st, nil)
	count := func(q string) int {
		code, body := do(t, "GET", srv.URL+api.Deliveries+q, "", "")
		require.Equal(t, http.StatusOK, code, body)
		var l []store.Record
		require.NoError(t, json.Unmarshal([]byte(body), &l))
		return len(l)
	}
	assert.Equal(t, 2, count(""), "30 days by default")
	assert.Equal(t, 1, count("?since=24h"))
	assert.Equal(t, 2, count("?since=7d"))
	assert.Equal(t, 3, count("?since=all"))
	assert.Equal(t, 1, count("?since=all&limit=1"))
	assert.Equal(t, 2, count("?since=all&offset=1"))
	assert.Equal(t, 1, count("?since=all&limit=1&offset=2"))
	assert.Equal(t, 0, count("?since=all&offset=3"))
	assert.Equal(t, 0, count("?since=all&service=web"))

	for _, q := range []string{"?since=soon", "?since=-1h", "?since=0d", "?limit=0", "?limit=x", "?offset=-1", "?offset=x"} {
		code, _ := do(t, "GET", srv.URL+api.Deliveries+q, "", "")
		assert.Equal(t, http.StatusBadRequest, code, q)
	}
	code, _ := do(t, "GET", srv.URL+api.Summary+"?since=soon", "", "")
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = do(t, "GET", srv.URL+api.Prefix+"nothing", "", "")
	assert.Equal(t, http.StatusNotFound, code)
}

// broken is a Store that can't be reached.
type broken struct{ store.Memory }

var _ store.Store = (*broken)(nil)

var errDown = errors.New("connection refused")

func (*broken) Add(context.Context, store.Record) (store.Record, error) {
	return store.Record{}, errDown
}
func (*broken) List(context.Context, store.Filter) ([]store.Record, error) { return nil, errDown }
func (*broken) Current(context.Context) ([]store.Record, error)            { return nil, errDown }
func (*broken) Ping(context.Context) error                                 { return errDown }

func TestStoreDown(t *testing.T) {
	srv := newServer(t, &broken{}, nil)
	code, body := do(t, "POST", srv.URL+api.Record, "good", delivery("a", "b", "success", ""))
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.NotContains(t, body, "connection refused")
	for _, p := range []string{api.Deliveries, api.Summary, api.Current} {
		code, _ := do(t, "GET", srv.URL+p, "", "")
		assert.Equal(t, http.StatusInternalServerError, code, p)
	}
	code, _ = do(t, "GET", srv.URL+"/readyz", "", "")
	assert.Equal(t, http.StatusServiceUnavailable, code)
	code, _ = do(t, "GET", srv.URL+"/healthz", "", "")
	assert.Equal(t, http.StatusOK, code, "alive, though not ready")
}

func TestFrontend(t *testing.T) {
	web := fstest.MapFS{
		"index.html":         {Data: []byte("<html>app</html>")},
		"assets/app-123.js":  {Data: []byte("js")},
		"favicon.svg":        {Data: []byte("<svg/>")},
		"assets/nested/x.js": {Data: []byte("x")},
	}
	srv := newServer(t, nil, web)
	get := func(p string) (*http.Response, string) {
		resp, err := http.Get(srv.URL + p)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	resp, body := get("/assets/app-123.js")
	assert.Equal(t, "js", body)
	assert.Contains(t, resp.Header.Get("Cache-Control"), "immutable")
	_, body = get("/favicon.svg")
	assert.Equal(t, "<svg/>", body)
	for _, p := range []string{"/", "/services/api", "/assets/"} {
		resp, body = get(p)
		assert.Equal(t, "<html>app</html>", body, p)
		assert.Equal(t, "no-cache", resp.Header.Get("Cache-Control"), p)
	}

	code, _ := do(t, "POST", srv.URL+"/", "", "")
	assert.Equal(t, http.StatusMethodNotAllowed, code)

	empty := newServer(t, nil, fstest.MapFS{})
	resp, err := http.Get(empty.URL + "/")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestSummarize(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 8, h, 0, 0, 0, time.UTC) }
	r := func(env, svc, status string, when time.Time, secs int) store.Record {
		return store.Record{At: when, Delivery: metrics.Delivery{Environment: env, Service: svc, Status: status, Duration: secs}}
	}
	s := Summarize([]store.Record{ // newest first
		r("staging", "api", "success", at(23).Add(2*time.Hour), 30),
		r("staging", "api", "failure", at(20), 500),
		r("staging", "api", "success", at(10), 90),
		r("production", "web", "cancelled", at(9), 0),
		r("production", "web", "success", at(8), 60),
	})
	assert.Equal(t, 5, s.Total)
	assert.Equal(t, 3, s.Succeeded)
	assert.Equal(t, 1, s.Failed)
	assert.Equal(t, 1, s.Cancelled)
	assert.Equal(t, 0.75, s.SuccessRate, "cancelled doesn't count")
	assert.Equal(t, 60.0, s.AvgDuration, "successes only")
	assert.Equal(t, []Day{{Day: "2026-12-08", Succeeded: 2, Failed: 1, Cancelled: 1}, {Day: "2026-12-09", Succeeded: 1}}, s.ByDay)
	require.Len(t, s.ByService, 2)
	first := s.ByService[0]
	assert.Equal(t, "api", first.Service)
	assert.Equal(t, 3, first.Total)
	assert.Equal(t, 1, first.Failed)
	assert.Equal(t, 60.0, first.AvgDuration)
	assert.Equal(t, 30, first.Last.Duration, "the newest")

	empty := Summarize(nil)
	assert.Equal(t, 0.0, empty.SuccessRate)
	assert.NotNil(t, empty.ByDay)
}

// The record path only takes writes: nothing is read back from it, so it can
// be exposed without the guard in front of reading.
func TestRecordPathWriteOnly(t *testing.T) {
	srv := newServer(t, &store.Memory{}, nil)
	code, _ := do(t, "GET", srv.URL+api.Record, "", "")
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = do(t, "POST", srv.URL+api.Deliveries, "good", delivery("a", "b", "success", ""))
	assert.Equal(t, http.StatusNotFound, code, "deliveries are read here, recorded at /api/record")
}

// Without Login, reading is open, and the frontend is told there's no
// signing in.
func TestMe_NoLogin(t *testing.T) {
	srv := newServer(t, nil, nil)
	code, body := do(t, "GET", srv.URL+api.Me, "", "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"login":false}`, body)
	code, _ = do(t, "GET", srv.URL+api.Deliveries, "", "")
	assert.Equal(t, http.StatusOK, code)
	code, _ = do(t, "GET", srv.URL+api.SignIn+"github", "", "")
	assert.Equal(t, http.StatusNotFound, code, "no sign-in routes")
}

// With Login, reading takes a session; recording, health and the frontend
// don't.
func TestLogin_GuardsReading(t *testing.T) {
	l, err := login.New(login.Config{URL: "https://waas.example.com", Providers: []login.ProviderConfig{{
		Name: "github", Title: "GitHub", Type: "github", ClientID: "id", ClientSecretEnv: "GH", Orgs: []string{"acme"},
	}}}, []byte(strings.Repeat("k", 32)), func(string) string { return "s" })
	require.NoError(t, err)
	srv := serve(t, &Server{Login: l, Web: fstest.MapFS{"index.html": {Data: []byte("<html>")}}})

	for _, path := range []string{api.Deliveries, api.Summary, api.Current} {
		code, body := do(t, "GET", srv.URL+path, "", "")
		assert.Equal(t, http.StatusUnauthorized, code, path)
		assert.JSONEq(t, `{"error":"sign in to read","login":true}`, body, path)
	}
	code, body := do(t, "GET", srv.URL+api.Me, "", "")
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.JSONEq(t, `{"error":"sign in to read","login":true,"providers":[{"name":"github","title":"GitHub"}]}`, body)

	code, _ = do(t, "POST", srv.URL+api.Record, "good", delivery("api", "staging", "success", ""))
	assert.Equal(t, http.StatusCreated, code, "pipelines record with keys and tokens, not sessions")
	for _, path := range []string{"/healthz", "/readyz", "/"} {
		code, _ = do(t, "GET", srv.URL+path, "", "")
		assert.Equal(t, http.StatusOK, code, path)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(srv.URL + api.SignIn + "github")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusFound, resp.StatusCode)
	assert.True(t, strings.HasPrefix(resp.Header.Get("Location"), "https://github.com/login/oauth/authorize?"))
}

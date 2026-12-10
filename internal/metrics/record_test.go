package metrics

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
)

var delivery = Delivery{Service: "api-staging", Environment: "staging", Status: "success", Duration: 95, ImageTag: "build-12-sha-0bf6e22"}

// gh is GitHub Actions running acme/api's run 77, with env over it.
func gh(env map[string]string) ci.GitHub {
	return ci.GitHub{Getenv: func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return map[string]string{"GITHUB_SHA": "0bf6e22aaaa", "GITHUB_ACTOR": "dev", "GITHUB_RUN_ID": "77",
			"GITHUB_REPOSITORY": "acme/api", "GITHUB_SERVER_URL": "https://github.com"}[k]
	}}
}

// A record carries the delivery, and the run's commit, author and links.
func TestSettings_Record(t *testing.T) {
	var got map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()
	_, recorded, err := Settings{URL: srv.URL, Key: "k"}.Record(context.Background(), gh(nil), delivery)
	if err != nil || !recorded {
		t.Fatal(recorded, err)
	}
	if key != "Bearer k" || got["commit_hash"] != "0bf6e22" || got["commit_author"] != "dev" || got["run_id"] != "77" ||
		got["run_url"] != "https://github.com/acme/api/actions/runs/77" || got["duration_seconds"] != float64(95) ||
		got["service"] != "api-staging" || got["triggered_by"] != "dev" {
		t.Fatalf("key %q, sent %v", key, got)
	}

	if _, recorded, err := (Settings{}).Record(context.Background(), gh(nil), delivery); err != nil || recorded {
		t.Errorf("no endpoint records nothing: %v, %v", recorded, err)
	}
}

// Without a key, the CI's OIDC token is sent, for waas-ui unless another
// audience is given; IDToken, when set, is sent as is.
func TestSettings_Record_OIDC(t *testing.T) {
	var authz string
	api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		authz = r.Header.Get("Authorization")
	}))
	defer api.Close()
	var audience string
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audience = r.URL.Query().Get("audience")
		_, _ = w.Write([]byte(`{"value":"from-github"}`))
	}))
	defer tokens.Close()
	c := gh(map[string]string{"ACTIONS_ID_TOKEN_REQUEST_URL": tokens.URL + "/?x=1", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "req"})
	record := func(s Settings) {
		t.Helper()
		s.URL = api.URL
		if _, _, err := s.Record(context.Background(), c, delivery); err != nil {
			t.Fatal(err)
		}
	}
	record(Settings{})
	if authz != "Bearer from-github" || audience != "waas-ui" {
		t.Fatalf("Authorization %q, audience %q", authz, audience)
	}
	record(Settings{Audience: "mine"})
	if audience != "mine" {
		t.Fatalf("audience %q", audience)
	}
	record(Settings{IDToken: "from-gitlab"})
	if authz != "Bearer from-gitlab" {
		t.Fatalf("Authorization %q", authz)
	}
	record(Settings{IDToken: "from-gitlab", Key: "k"})
	if authz != "Bearer k" {
		t.Fatalf("a key is sent instead of a token: Authorization %q", authz)
	}
}

// MetricsURL is an endpoint of your own, POSTed to as it is; with the WaaS
// UI's URL too, nothing is sent.
func TestSettings_Record_OwnEndpoint(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
	}))
	defer srv.Close()
	ctx := context.Background()
	if _, _, err := (Settings{MetricsURL: srv.URL + "/hooks/deliveries", Key: "k"}).Record(ctx, gh(nil), delivery); err != nil || path != "/hooks/deliveries" {
		t.Fatalf("path %q: %v", path, err)
	}
	path = ""
	_, _, err := Settings{URL: srv.URL, MetricsURL: srv.URL, Key: "k"}.Record(ctx, gh(nil), delivery)
	if err == nil || !strings.Contains(err.Error(), "both set") || path != "" {
		t.Fatalf("both set: path %q, %v", path, err)
	}
}

// The link is the WaaS UI's page for the delivery, or Link filled in.
func TestSettings_Record_Link(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	ctx := context.Background()
	if link, _, err := (Settings{URL: srv.URL, Key: "k"}).Record(ctx, gh(nil), delivery); err != nil || link != srv.URL+"/?environment=staging&service=api-staging" {
		t.Errorf("the WaaS UI's link: %q, %v", link, err)
	}
	s := Settings{URL: srv.URL, Key: "k", Link: "https://g.example/{service}/{commit}"}
	if link, _, err := s.Record(ctx, gh(nil), delivery); err != nil || link != "https://g.example/api-staging/0bf6e22" {
		t.Errorf("the template: %q, %v", link, err)
	}
}

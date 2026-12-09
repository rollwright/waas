package metrics

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/notify"
)

func record(t *testing.T, args ...string) (string, error) {
	t.Helper()
	gh := ci.GitHub{Getenv: func(k string) string {
		return map[string]string{"GITHUB_SHA": "0bf6e22aaaa", "GITHUB_ACTOR": "dev", "GITHUB_RUN_ID": "77",
			"GITHUB_REPOSITORY": "acme/api", "GITHUB_SERVER_URL": "https://github.com"}[k]
	}}
	var out bytes.Buffer
	cmd := Command(func() ci.Context { return gh })
	cmd.SetArgs(append([]string{"record"}, args...))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	err := cmd.Execute()
	return out.String(), err
}

func TestRecord(t *testing.T) {
	var got map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()
	t.Setenv("WAAS_API_KEY", "from-env")
	out, err := record(t, "--url", srv.URL, "--service", "api-staging", "--environment", "staging",
		"--status", "success", "--duration", "95", "--image-tag", "build-12-sha-0bf6e22", "--service-type", "nx")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if key != "Bearer from-env" || got["commit_hash"] != "0bf6e22" || got["commit_author"] != "dev" || got["run_id"] != "77" ||
		got["run_url"] != "https://github.com/acme/api/actions/runs/77" || got["duration_seconds"] != float64(95) ||
		got["service_type"] != "nx" || got["triggered_by"] != "dev" {
		t.Fatalf("key %q, sent %v", key, got)
	}
}

func TestRecordFromResult(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()
	t.Setenv("WAAS_API_KEY", "k")
	file := filepath.Join(t.TempDir(), "result.json")
	r := notify.Result{Service: "api-shop", Environment: "production", Outcome: "built", Status: "failure", Tag: "build-3-sha-0bf6e22", Duration: 61, ServiceType: "backend"}
	if err := r.Write(file); err != nil {
		t.Fatal(err)
	}
	if out, err := record(t, "--url", srv.URL, "--result", file, "--status", "success"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got["service"] != "api-shop" || got["environment"] != "production" || got["status"] != "success" ||
		got["image_tag"] != "build-3-sha-0bf6e22" || got["duration_seconds"] != float64(61) || got["service_type"] != "backend" || got["outcome"] != "built" {
		t.Fatalf("sent %v", got)
	}
}

func TestRecordWithoutAPI(t *testing.T) {
	t.Setenv("WAAS_API_URL", "")
	out, err := record(t, "--service", "a", "--environment", "e", "--status", "success")
	if err != nil || !strings.Contains(out, "nothing recorded") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := record(t, "--service", "a"); err == nil {
		t.Fatal("missing flags: no error")
	}
}

// Without a key, the CI's OIDC token is sent, for waas-ui unless another
// audience is given; $WAAS_API_ID_TOKEN, when set, is sent as is.
func TestRecordWithOIDC(t *testing.T) {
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
	gh := ci.GitHub{Getenv: func(k string) string {
		return map[string]string{"ACTIONS_ID_TOKEN_REQUEST_URL": tokens.URL + "/?x=1", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "req"}[k]
	}}
	run := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		cmd := Command(func() ci.Context { return gh })
		cmd.SetArgs(append([]string{"record", "--url", api.URL, "--service", "a", "--environment", "e", "--status", "success"}, args...))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
	}
	t.Setenv("WAAS_API_KEY", "")
	t.Setenv("WAAS_API_AUDIENCE", "")
	t.Setenv("WAAS_API_ID_TOKEN", "")

	run()
	if authz != "Bearer from-github" || audience != "waas-ui" {
		t.Fatalf("Authorization %q, audience %q", authz, audience)
	}
	run("--audience", "waas-ui")
	if audience != "waas-ui" {
		t.Fatalf("audience %q", audience)
	}
	t.Setenv("WAAS_API_ID_TOKEN", "from-gitlab")
	run()
	if authz != "Bearer from-gitlab" {
		t.Fatalf("Authorization %q", authz)
	}
	run("--key", "k")
	if authz != "Bearer k" {
		t.Fatalf("a key is sent instead of a token: Authorization %q", authz)
	}
}

// --metrics-url is an endpoint of your own, POSTed to as it is; with the WaaS
// UI's URL too, nothing is sent.
func TestRecordToOwnEndpoint(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
	}))
	defer srv.Close()
	t.Setenv("WAAS_API_URL", "")
	t.Setenv("WAAS_API_KEY", "k")
	t.Setenv("WAAS_METRICS_URL", srv.URL+"/hooks/deliveries")
	if out, err := record(t, "--service", "a", "--environment", "e", "--status", "success"); err != nil || path != "/hooks/deliveries" {
		t.Fatalf("path %q: %v %s", path, err, out)
	}

	path = ""
	t.Setenv("WAAS_API_URL", srv.URL)
	out, err := record(t, "--service", "a", "--environment", "e", "--status", "success")
	if err == nil || !strings.Contains(err.Error(), "both set") || path != "" {
		t.Fatalf("both set: path %q, %v %s", path, err, out)
	}
}

// The recorded delivery's link is printed and goes in the run's summary: the
// WaaS UI's page for it, or --link filled in.
func TestRecordLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	t.Setenv("WAAS_METRICS_URL", "")
	t.Setenv("WAAS_METRICS_LINK", "")
	t.Setenv("WAAS_API_KEY", "k")
	summary := filepath.Join(t.TempDir(), "summary.md")
	gh := ci.GitHub{Getenv: func(k string) string {
		return map[string]string{"GITHUB_STEP_SUMMARY": summary, "GITHUB_SHA": "0bf6e22aaaa"}[k]
	}}
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := Command(func() ci.Context { return gh })
		cmd.SetArgs(append([]string{"record", "--service", "api-staging", "--environment", "staging", "--status", "success"}, args...))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String()
	}

	ui := srv.URL + "/?environment=staging&service=api-staging"
	if out := run("--url", srv.URL); !strings.Contains(out, "🔗 "+ui) {
		t.Errorf("the WaaS UI's link isn't printed:\n%s", out)
	}
	if out := run("--url", srv.URL, "--link", "https://g.example/{service}/{commit}"); !strings.Contains(out, "🔗 https://g.example/api-staging/0bf6e22") {
		t.Errorf("the template isn't filled:\n%s", out)
	}
	got, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	want := "📊 [api-staging in staging](" + ui + ")\n📊 [api-staging in staging](https://g.example/api-staging/0bf6e22)\n"
	if string(got) != want {
		t.Errorf("summary:\n%s\nwant:\n%s", got, want)
	}
}

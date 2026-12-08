package metrics

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
		key = r.Header.Get("X-API-Key")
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
	if key != "from-env" || got["commit_hash"] != "0bf6e22" || got["commit_author"] != "dev" || got["pipeline_id"] != "77" ||
		got["actions_url"] != "https://github.com/acme/api/actions/runs/77" || got["duration_seconds"] != float64(95) ||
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
	file := filepath.Join(t.TempDir(), "result.json")
	r := notify.Result{Service: "api-shop", Environment: "production", Status: "failure", Tag: "build-3-sha-0bf6e22", Duration: 61, ServiceType: "backend"}
	if err := r.Write(file); err != nil {
		t.Fatal(err)
	}
	if out, err := record(t, "--url", srv.URL, "--result", file, "--status", "success"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got["service"] != "api-shop" || got["environment"] != "production" || got["status"] != "success" ||
		got["image_tag"] != "build-3-sha-0bf6e22" || got["duration_seconds"] != float64(61) || got["service_type"] != "backend" {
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

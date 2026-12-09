package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/command"
)

func load(t *testing.T, c ci.Context, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := Command(func() ci.Context { return c })
	cmd.SetArgs(append([]string{"load"}, args...))
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

func TestLoad_Env(t *testing.T) {
	t.Setenv("GIT_TOKEN", "it's")
	t.Setenv("ARTIFACT_REGISTRY", "reg.example/p")
	out, msg, err := load(t, &ci.Plain{}, "--name", "GIT_TOKEN,ARTIFACT_REGISTRY")
	if err != nil {
		t.Fatal(err)
	}
	if out != "export GIT_TOKEN='it'\\''s'\nexport ARTIFACT_REGISTRY='reg.example/p'\n" {
		t.Errorf("exports:\n%s", out)
	}
	if strings.Contains(msg, "reg.example") || !strings.Contains(msg, "GIT_TOKEN, ARTIFACT_REGISTRY") {
		t.Errorf("the message shows a value, or misses a name: %s", msg)
	}
	// A shell reads the quoting back as written.
	got, err := command.Run(context.Background(), command.Shell(out+`printf %s "$GIT_TOKEN"`))
	if err != nil || got.Stdout != "it's" {
		t.Errorf("eval gave %q, %v", got.Stdout, err)
	}

	_, _, err = load(t, &ci.Plain{}, "--name", "GIT_TOKEN,NOPE_ONE,NOPE_TWO")
	if err == nil || err.Error() != "the environment has no NOPE_ONE, NOPE_TWO" {
		t.Errorf("missing: %v", err)
	}
}

func TestLoad_VaultInGitHub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"value": "oidc-" + r.URL.Query().Get("audience")})
		case "/v1/auth/jwt/login":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["jwt"] != "oidc-vault" || in["role"] != "deliver" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"auth": map[string]string{"client_token": "s.t"}})
		case "/v1/secret/data/shop":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": map[string]string{"GIT_TOKEN": "g"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	envFile := filepath.Join(t.TempDir(), "env")
	var masks bytes.Buffer
	gh := ci.GitHub{Stdout: &masks, Getenv: func(k string) string {
		return map[string]string{"GITHUB_ENV": envFile, "ACTIONS_ID_TOKEN_REQUEST_URL": srv.URL + "/token?x=1", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "r"}[k]
	}}
	t.Setenv("VAULT_TOKEN", "")
	out, _, err := load(t, gh, "--from", "vault", "--vault-addr", srv.URL, "--vault-path", "secret/data/shop",
		"--vault-role", "deliver", "--audience", "vault", "--name", "GIT_TOKEN")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(envFile)
	if out != "" || masks.String() != "::add-mask::g\n" || !strings.Contains(string(raw), "\ng\n") {
		t.Errorf("stdout %q, masks %q, GITHUB_ENV:\n%s", out, masks.String(), raw)
	}
	if _, _, err := load(t, gh, "--from", "s3"); err == nil {
		t.Error("an unknown source: no error")
	}
}

// Where a delivery's record goes is loaded when it's there, and never missing.
func TestLoad_ReportOptional(t *testing.T) {
	t.Setenv("GIT_TOKEN", "g")
	t.Setenv("WAAS_API_URL", "")
	t.Setenv("WAAS_API_KEY", "")
	t.Setenv("WAAS_METRICS_LINK", "")
	t.Setenv("WAAS_METRICS_URL", "https://metrics.example/deliveries")
	out, _, err := load(t, &ci.Plain{}, "--name", "GIT_TOKEN")
	if err != nil {
		t.Fatal(err)
	}
	if out != "export GIT_TOKEN='g'\nexport WAAS_METRICS_URL='https://metrics.example/deliveries'\n" {
		t.Errorf("exports:\n%s", out)
	}
}

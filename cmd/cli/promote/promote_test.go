package promote

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
)

// outputs runs waas promote decide with args, as GitHub Actions, and
// returns the outputs written.
func outputs(t *testing.T, args ...string) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out")
	t.Setenv("GITHUB_OUTPUT", path)
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary"))
	cmd := Command(func() ci.Context { return ci.GitHub{} })
	cmd.SetArgs(append([]string{"decide"}, args...))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	lines := strings.Split(string(raw), "\n")
	for i := 0; i < len(lines); i++ {
		key, delim, ok := strings.Cut(lines[i], "<<")
		if !ok {
			continue
		}
		var val []string
		for i++; i < len(lines) && lines[i] != delim; i++ {
			val = append(val, lines[i])
		}
		out[key] = strings.Join(val, "\n")
	}
	return out
}

func TestDecide(t *testing.T) {
	// The API: aaaaaaa is the delivered code, bbbbbbb differs from it.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/shop/app/compare/aaaaaaa...cccccccccccccccccccccccccccccccccccccccc" &&
			r.URL.Path != "/repos/shop/app/compare/bbbbbbb...cccccccccccccccccccccccccccccccccccccccc" {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "aaaaaaa") {
			_, _ = io.WriteString(w, `{"files":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"files":[{"filename":"main.go"}]}`)
	}))
	defer api.Close()
	t.Setenv("GITHUB_REPOSITORY", "shop/app")
	t.Setenv("GITHUB_SHA", "cccccccccccccccccccccccccccccccccccccccc")

	dir := t.TempDir()
	values := filepath.Join(dir, "environment", "staging", "backend.yaml")
	if err := os.MkdirAll(filepath.Dir(values), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(tag string) {
		t.Helper()
		if err := os.WriteFile(values, []byte("services:\n  api-staging:\n    tag: "+tag+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	decide := func(service string) map[string]string {
		t.Helper()
		return outputs(t, "--dir", dir, "--service", service, "--environment", "staging",
			"--default-repository", "reg.example/p/api-staging", "--api", api.URL)
	}

	write("build-7-sha-aaaaaaa")
	out := decide("api-staging")
	if out["promote"] != "true" || out["tag"] != "build-7-sha-aaaaaaa" || out["repository"] != "reg.example/p/api-staging" {
		t.Errorf("same code: %v", out)
	}

	write("build-8-sha-bbbbbbb")
	if out := decide("api-staging"); out["promote"] != "false" {
		t.Errorf("different code: %v", out)
	}

	write("latest")
	if out := decide("api-staging"); out["promote"] != "false" {
		t.Errorf("no commit in the tag: %v", out)
	}

	// An image that can't be read builds, as the old shell did.
	if err := os.WriteFile(values, []byte("services:\n  api-staging:\n    tag: [a, b]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := decide("api-staging"); out["promote"] != "false" || !strings.Contains(out["reason"], "building") {
		t.Errorf("unreadable image: %v", out)
	}

	if out := decide("web-staging"); out["promote"] != "false" || !strings.Contains(out["reason"], "building") {
		t.Errorf("not in the values: %v", out)
	}
}

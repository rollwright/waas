package deliver

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ggcr "github.com/google/go-containerregistry/pkg/registry"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/command"
	"github.com/rollwright/waas/internal/notify"
)

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := command.Output(context.Background(), command.Command{Args: args, Dir: dir})
	if err != nil {
		t.Fatalf("%s: %v", strings.Join(args, " "), err)
	}
	return out
}

// gitopsOrigin is a bare GitOps repository holding api-staging at tag.
func gitopsOrigin(t *testing.T, tag string) string {
	t.Helper()
	if !command.Succeeds(context.Background(), command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	origin, seed := filepath.Join(dir, "origin.git"), filepath.Join(dir, "seed")
	sh(t, dir, "git", "init", "-q", "--bare", "-b", "main", origin)
	sh(t, dir, "git", "clone", "-q", origin, seed)
	values := filepath.Join(seed, "environment", "staging", "backend.yaml")
	if err := os.MkdirAll(filepath.Dir(values), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(values, []byte("services:\n  api-staging:\n    tag: "+tag+" # pinned by waas\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "seed")
	sh(t, seed, "git", "push", "-q", "origin", "HEAD:main")
	return origin
}

// deliver runs waas deliver as GitHub Actions run 12 of commit 0bf6e22…,
// returning its outputs file and log.
func deliver(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	outFile := filepath.Join(t.TempDir(), "out")
	gh := ci.GitHub{Getenv: func(k string) string {
		return map[string]string{
			"GITHUB_RUN_NUMBER": "12", "GITHUB_SHA": "0bf6e22aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "GITHUB_REPOSITORY": "acme/api",
			"GITHUB_OUTPUT": outFile, "GITHUB_STEP_SUMMARY": filepath.Join(filepath.Dir(outFile), "summary"),
		}[k]
	}}
	var log bytes.Buffer
	cmd := Command(func() ci.Context { return gh })
	cmd.SetArgs(append([]string{"--service", "api-staging", "--environment", "staging", "--registry", "reg.example/p"}, args...))
	cmd.SetOut(&log)
	cmd.SetErr(&log)
	err := cmd.Execute()
	raw, _ := os.ReadFile(outFile)
	return string(raw), log.String(), err
}

func output(raw, key string) string {
	lines := strings.Split(raw, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, key+"<<") && i+1 < len(lines) {
			return lines[i+1]
		}
	}
	return ""
}

func TestDeliver_DecideAndUnchanged(t *testing.T) {
	origin := gitopsOrigin(t, "build-12-sha-0bf6e22")

	// The values hold this run's tag: a re-run stops, unchanged.
	out, log, err := deliver(t, "--gitops-repo", origin, "--until", "decide")
	if err != nil || output(out, "outcome") != "unchanged" || output(out, "no-changes") != "true" || output(out, "status") != "success" {
		t.Errorf("re-run: %v\n%s\n%s", err, out, log)
	}
	// Another tag: a build is needed.
	out, _, err = deliver(t, "--gitops-repo", origin, "--until", "decide", "--tag", "build-13-sha-1111111")
	if err != nil || output(out, "outcome") != "build-needed" || output(out, "needs-build") != "true" {
		t.Errorf("decide: %v\n%s", err, out)
	}
	// Failing, the outputs and the result still say so.
	result := filepath.Join(t.TempDir(), "result.json")
	out, _, err = deliver(t, "--gitops-repo", filepath.Join(t.TempDir(), "nope.git"), "--result", result)
	if err == nil || output(out, "status") != "failure" {
		t.Errorf("no repository: %v\n%s", err, out)
	}
	if rs, rerr := notify.Read(filepath.Dir(result)); rerr != nil || len(rs) != 1 ||
		rs[0] != (notify.Result{Service: "api-staging", Environment: "staging", Status: "failure", Tag: "build-12-sha-0bf6e22"}) {
		t.Errorf("result: %+v %v", rs, rerr)
	}
	for _, args := range [][]string{{"--until", "later", "--gitops-dir", "."}, {"--gitops-dir", ".", "--registry", ""}} {
		if _, _, err := deliver(t, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

// A delivery records itself where $WAAS_METRICS_URL says: a failure is
// recorded, an unchanged run isn't.
func TestDeliver_Records(t *testing.T) {
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posts = append(posts, r.Header.Get("Authorization")+" "+string(body))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv("WAAS_METRICS_URL", srv.URL)
	t.Setenv("WAAS_API_KEY", "k")

	origin := gitopsOrigin(t, "build-12-sha-0bf6e22")
	if _, log, err := deliver(t, "--gitops-repo", origin); err != nil || len(posts) != 0 {
		t.Errorf("unchanged: %v, posts %q\n%s", err, posts, log)
	}
	if _, _, err := deliver(t, "--gitops-repo", filepath.Join(t.TempDir(), "nope.git")); err == nil {
		t.Fatal("no repository: no error")
	}
	if len(posts) != 1 || !strings.HasPrefix(posts[0], "Bearer k ") || !strings.Contains(posts[0], `"status":"failure"`) ||
		!strings.Contains(posts[0], `"service":"api-staging"`) {
		t.Errorf("a failure is recorded: %q", posts)
	}
}

// TestDeliver_Built delivers for real: a Docker build pushed to a registry in
// memory, written to a GitOps repository on disk. It runs where Docker does.
func TestDeliver_Built(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("docker", "info")) {
		t.Skip("docker not available")
	}
	origin := gitopsOrigin(t, "build-1-sha-aaaaaaa")
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Dockerfile"), []byte("FROM scratch\nCOPY note /note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "note"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, log, err := deliver(t, "--gitops-repo", origin, "--registry", host+"/shop", "--insecure",
		"--dockerfile", filepath.Join(app, "Dockerfile"), "--context", app, "--root", app)
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if output(out, "outcome") != "built" || output(out, "image-tag") != "build-12-sha-0bf6e22" {
		t.Errorf("outputs:\n%s", out)
	}
	check := filepath.Join(t.TempDir(), "check")
	sh(t, filepath.Dir(check), "git", "clone", "-q", origin, check)
	raw, _ := os.ReadFile(filepath.Join(check, "environment", "staging", "backend.yaml"))
	if string(raw) != "services:\n  api-staging:\n    tag: build-12-sha-0bf6e22 # pinned by waas\n" {
		t.Errorf("values:\n%s", raw)
	}
	if msg := sh(t, check, "git", "log", "-1", "--format=%an %s"); msg != "waas staging: Update api-staging to build-12-sha-0bf6e22" {
		t.Errorf("commit: %s", msg)
	}
}

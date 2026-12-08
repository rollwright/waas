package gitops

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/command"
)

// run runs waas gitops with args, reporting to GitHub Actions as the
// environment describes it.
func run(args []string, stdout io.Writer) error {
	cmd := Command(func() ci.Context { return ci.GitHub{} })
	cmd.SetArgs(args[1:]) // past "gitops"
	cmd.SetOut(stdout)
	cmd.SetErr(io.Discard)
	return cmd.Execute()
}

// outputs runs args with GITHUB_OUTPUT set and returns the outputs written.
func outputs(t *testing.T, args ...string) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out")
	t.Setenv("GITHUB_OUTPUT", path)
	if os.Getenv("GITHUB_STEP_SUMMARY") == "" {
		t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary"))
	}
	if err := run(args, &bytes.Buffer{}); err != nil {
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

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	r, err := command.Run(context.Background(), command.Command{Args: append([]string{"git"}, args...), Dir: dir})
	if err == nil {
		err = r.Err()
	}
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(r.Stdout)
}

// gitopsRepo is a bare GitOps repository with one values file, and a
// checkout of it.
func gitopsRepo(t *testing.T) (origin, checkout string) {
	t.Helper()
	if !command.Succeeds(context.Background(), command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	// No git configuration, as on a CI runner: waas must bring the identity.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	origin, checkout = filepath.Join(dir, "origin.git"), filepath.Join(dir, "checkout")
	git(t, dir, "init", "-q", "--bare", "-b", "main", origin)
	git(t, dir, "clone", "-q", origin, checkout)
	values := filepath.Join(checkout, "environment", "staging", "backend.yaml")
	if err := os.MkdirAll(filepath.Dir(values), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "services:\n  # the API\n  api-staging:\n    tag: build-1-sha-aaaaaaa # first\n    port: 8080\n"
	if err := os.WriteFile(values, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, checkout, "add", ".")
	git(t, checkout, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "seed")
	git(t, checkout, "push", "-q", "origin", "HEAD:main")
	return origin, checkout
}

func TestGitops(t *testing.T) {
	origin, checkout := gitopsRepo(t)
	t.Setenv("GITHUB_SHA", "0123456789abcdef")
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary"))
	common := []string{"--dir", checkout, "--service", "api-staging", "--environment", "staging"}

	got := outputs(t, append([]string{"gitops", "find"}, common...)...)
	if got["found"] != "true" || got["file"] != "environment/staging/backend.yaml" || got["tag"] != `."services"."api-staging"."tag"` {
		t.Errorf("find: %v", got)
	}
	got = outputs(t, "gitops", "find", "--must-exist=false", "--dir", checkout, "--service", "web-staging", "--environment", "staging")
	if got["found"] != "false" {
		t.Errorf("find, missing: %v", got)
	}
	if err := run([]string{"gitops", "find", "--dir", checkout, "--service", "web-staging", "--environment", "staging"}, &bytes.Buffer{}); err == nil {
		t.Error("find, missing, must exist: no error")
	}

	got = outputs(t, append([]string{"gitops", "confirm", "--image-tag", "build-1-sha-aaaaaaa"}, common...)...)
	if got["no-changes"] != "true" {
		t.Errorf("confirm, same: %v", got)
	}
	got = outputs(t, append([]string{"gitops", "confirm", "--image-tag", "build-2-sha-bbbbbbb"}, common...)...)
	if got["no-changes"] != "false" {
		t.Errorf("confirm, new: %v", got)
	}

	got = outputs(t, append([]string{"gitops", "write", "--image-tag", "build-2-sha-bbbbbbb", "--push", "--result", "built and signed"}, common...)...)
	if got["no-changes"] != "false" || got["image"] != "build-2-sha-bbbbbbb" {
		t.Errorf("write: %v", got)
	}
	check := filepath.Join(t.TempDir(), "check")
	git(t, filepath.Dir(check), "clone", "-q", origin, check)
	raw, _ := os.ReadFile(filepath.Join(check, "environment", "staging", "backend.yaml"))
	if string(raw) != "services:\n  # the API\n  api-staging:\n    tag: build-2-sha-bbbbbbb # first\n    port: 8080\n" {
		t.Errorf("pushed values:\n%s", raw)
	}
	if msg := git(t, check, "log", "-1", "--format=%s"); msg != "staging: Update api-staging to build-2-sha-bbbbbbb" {
		t.Errorf("commit: %s", msg)
	}
	summary, _ := os.ReadFile(os.Getenv("GITHUB_STEP_SUMMARY"))
	for _, want := range []string{"| Result | built and signed |", "| Commit | `0123456` |", "| GitOps | `environment/staging/backend.yaml` |"} {
		if !strings.Contains(string(summary), want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}

	// Again: nothing to commit.
	got = outputs(t, append([]string{"gitops", "write", "--image-tag", "build-2-sha-bbbbbbb", "--push"}, common...)...)
	if got["no-changes"] != "true" {
		t.Errorf("write again: %v", got)
	}

	got = outputs(t, append([]string{"gitops", "get"}, common...)...)
	if got["found"] != "true" || got["tag"] != "build-2-sha-bbbbbbb" {
		t.Errorf("get: %v", got)
	}
}

func TestGitops_Target(t *testing.T) {
	got := outputs(t, "gitops", "target", "--target", `{"path": "env/prod/app.yaml", "key": ".\"apps\".\"web\"", "ref": ".\"apps\".\"web\".\"image\""}`)
	if got["path"] != "env/prod/app.yaml" || got["ref"] != `."apps"."web"."image"` || got["tag"] != "" {
		t.Errorf("target: %v", got)
	}
	for args, want := range map[string]string{
		`gitops target --target {"path":"../x","key":".\"a\"","tag":".\"a\".\"t\""}`: "inside the GitOps repository",
		`gitops target --target {"path":"x","key":".\"a\""}`:                         "writes no image field",
		`gitops target --target {"paht":"x"}`:                                        "not a target",
		`gitops target --service a`:                                                  "default target",
	} {
		if err := run(strings.Fields(args), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

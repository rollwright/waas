package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ggcr "github.com/google/go-containerregistry/pkg/registry"

	"github.com/rollwright/waas/internal/command"
)

func TestPreflight(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "clone")
	for _, args := range [][]string{
		{"git", "init", "-q", "--bare", "-b", "main", origin},
		{"git", "clone", "-q", origin, clone},
		{"git", "-C", clone, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "seed"},
		{"git", "-C", clone, "push", "-q", "origin", "HEAD:main"},
	} {
		if err := command.Exec(ctx, command.Args(args[0], args[1:]...)); err != nil {
			t.Fatal(err)
		}
	}

	preflight := func(args ...string) error {
		cmd := preflightCmd()
		cmd.SetArgs(append(args, "--insecure"))
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		return cmd.ExecuteContext(ctx)
	}
	if err := preflight("--registry", host+"/shop/api", "--gitops-dir", clone); err != nil {
		t.Errorf("both reachable: %v", err)
	}
	// Every check runs, and each failure is listed.
	err := preflight("--registry", "127.0.0.1:1/shop/api", "--gitops-dir", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "127.0.0.1:1") || !strings.Contains(err.Error(), "GitOps") {
		t.Errorf("both failing: %v", err)
	}
	if err := preflight(); err == nil {
		t.Error("nothing to check: no error")
	}
}

// An online plan reads the GitOps checkout and checks the pushes: only what
// changes delivers, each entry marked checked; the summary shows the
// changes as terraform plan does.
func TestPlan_Online(t *testing.T) {
	t.Setenv("WAAS_MERGED", "true")
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("ARTIFACT_REGISTRY", "")
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "clone")
	values := filepath.Join(clone, "environment", "staging", "backend.yaml")
	for _, step := range []func() error{
		func() error {
			return command.Exec(ctx, command.Args("git", "init", "-q", "--bare", "-b", "main", origin))
		},
		func() error { return command.Exec(ctx, command.Args("git", "clone", "-q", origin, clone)) },
		func() error { return os.MkdirAll(filepath.Dir(values), 0o755) },
		func() error {
			return os.WriteFile(values, []byte("services:\n  a-s:\n    tag: build-1-sha-aaaaaaa\n  b-s:\n    tag: build-2-sha-bbbbbbb\n"), 0o644)
		},
		func() error { return command.Exec(ctx, command.Args("git", "-C", clone, "add", ".")) },
		func() error {
			return command.Exec(ctx, command.Args("git", "-C", clone, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "seed"))
		},
		func() error {
			return command.Exec(ctx, command.Args("git", "-C", clone, "push", "-q", "origin", "HEAD:main"))
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "s.json")
	doc := `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "domain": "s"}]}, "services": [{"name": "a"}, {"name": "b"}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := func(tag string) (map[string]string, string) {
		return inGitHub(t, "plan", "-f", file, "--branch", "dev", "--registry", host+"/shop", "--gitops-dir", clone,
			"--tag", tag, "--insecure")
	}

	got, summary := plan("build-2-sha-bbbbbbb")
	if got["deliver"] != "true" || got["changes"] != "1" {
		t.Errorf("outputs: %v", got)
	}
	var matrix []map[string]any
	if err := json.Unmarshal([]byte(got["matrix"]), &matrix); err != nil || len(matrix) != 1 {
		t.Fatalf("matrix %s: %v", got["matrix"], err)
	}
	if a := matrix[0]; a["name"] != "a" || a["action"] != "build" || a["preflight"] != true || a["next"] != "build-2-sha-bbbbbbb" {
		t.Errorf("a: %v", a)
	}
	for _, want := range []string{"### Changes", "| build | `a` | `build-1-sha-aaaaaaa` | `build-2-sha-bbbbbbb` |",
		"| unchanged | `b` | `build-2-sha-bbbbbbb` | `build-2-sha-bbbbbbb` |", "**Plan:** 1 to build, 0 to promote, 1 unchanged."} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}

	// The values hold this run's image everywhere: nothing delivers.
	if err := os.WriteFile(values, []byte("services:\n  a-s:\n    tag: build-3-sha-ccccccc\n  b-s:\n    tag: build-3-sha-ccccccc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, summary = plan("build-3-sha-ccccccc")
	if got["deliver"] != "false" || got["changes"] != "0" || got["matrix"] != "[]" {
		t.Errorf("no changes: %v", got)
	}
	if !strings.Contains(summary, "**No changes:** staging runs every image already.") {
		t.Errorf("summary:\n%s", summary)
	}

	// Online without a registry says how to go on.
	if err := run([]string{"plan", "-f", file, "--branch", "dev", "--gitops-dir", clone}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "--offline") {
		t.Errorf("no registry: %v", err)
	}
}

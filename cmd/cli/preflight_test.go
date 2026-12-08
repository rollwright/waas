package cli

import (
	"bytes"
	"context"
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

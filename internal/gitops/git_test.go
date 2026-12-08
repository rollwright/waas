package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rollwright/waas/internal/command"
)

// repo makes a bare origin holding values.yaml, and returns it with a
// clone of it.
func repo(t *testing.T) (origin, clone string) {
	t.Helper()
	if !command.Succeeds(context.Background(), command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	// No git configuration, as on a CI runner: waas must bring the identity.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	origin = filepath.Join(dir, "origin.git")
	seed := filepath.Join(dir, "seed")
	sh(t, dir, "git", "init", "-q", "--bare", "-b", "main", origin)
	sh(t, dir, "git", "clone", "-q", origin, seed)
	writeFile(t, filepath.Join(seed, "values.yaml"), "services:\n  api:\n    tag: a\n  web:\n    tag: a\n")
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "seed")
	sh(t, seed, "git", "push", "-q", "origin", "HEAD:main")
	return origin, clonedFrom(t, origin)
}

func clonedFrom(t *testing.T, origin string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "clone")
	sh(t, filepath.Dir(dir), "git", "clone", "-q", "-b", "main", origin, dir)
	return dir
}

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	r, err := command.Run(context.Background(), command.Command{Args: args, Dir: dir})
	if err == nil {
		err = r.Err()
	}
	if err != nil {
		t.Fatalf("%s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(r.Stdout)
}

func setTag(t *testing.T, dir, service, tag string) {
	t.Helper()
	file := filepath.Join(dir, "values.yaml")
	raw, _ := os.ReadFile(file)
	doc, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Set(Path{"services", service, "tag"}, tag); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, doc.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

var me = Author{Name: "waas", Email: "waas@example.dev"}

func TestCommitAndPush(t *testing.T) {
	ctx := context.Background()
	origin, clone := repo(t)
	g := Git{Dir: clone, Author: me}

	if changed, err := g.Commit(ctx, "values.yaml", "nothing"); err != nil || changed {
		t.Fatalf("unchanged: %v, %v", changed, err)
	}

	// Another run pushed web first: api's push rebases on it.
	other := clonedFrom(t, origin)
	setTag(t, other, "web", "b")
	sh(t, other, "git", "-c", "user.name=o", "-c", "user.email=o@o", "commit", "-qam", "web")
	sh(t, other, "git", "push", "-q", "origin", "HEAD:main")

	setTag(t, clone, "api", "b")
	if changed, err := g.Commit(ctx, "values.yaml", "staging: Update api to b"); err != nil || !changed {
		t.Fatalf("changed: %v, %v", changed, err)
	}
	if err := g.CanPush(ctx); err != nil {
		t.Fatalf("can push: %v", err)
	}
	if err := (Git{Dir: t.TempDir()}).CanPush(ctx); err == nil {
		t.Error("not a checkout: can push")
	}
	if err := g.Push(ctx, "main", 3); err != nil {
		t.Fatal(err)
	}
	if out := sh(t, clone, "git", "ls-remote", "origin", "waas-preflight"); out != "" {
		t.Errorf("the dry run created a branch: %s", out)
	}
	check := clonedFrom(t, origin)
	got, _ := os.ReadFile(filepath.Join(check, "values.yaml"))
	if string(got) != "services:\n  api:\n    tag: b\n  web:\n    tag: b\n" {
		t.Errorf("origin holds:\n%s", got)
	}
	if log := sh(t, check, "git", "log", "-1", "--format=%an <%ae> %s"); log != "waas <waas@example.dev> staging: Update api to b" {
		t.Errorf("commit: %s", log)
	}
}

func TestPush_Conflict(t *testing.T) {
	ctx := context.Background()
	origin, clone := repo(t)
	other := clonedFrom(t, origin)
	setTag(t, other, "api", "other")
	sh(t, other, "git", "-c", "user.name=o", "-c", "user.email=o@o", "commit", "-qam", "api other")
	sh(t, other, "git", "push", "-q", "origin", "HEAD:main")

	setTag(t, clone, "api", "mine")
	g := Git{Dir: clone, Author: me}
	if _, err := g.Commit(ctx, "values.yaml", "api mine"); err != nil {
		t.Fatal(err)
	}
	err := g.Push(ctx, "main", 3)
	if err == nil || !strings.Contains(err.Error(), "rebasing on origin/main") {
		t.Errorf("conflict: %v", err)
	}
	if status := sh(t, clone, "git", "status", "--porcelain"); status != "" {
		t.Errorf("the rebase was left in progress: %q", status)
	}
}

func TestPush_Retries(t *testing.T) {
	pushes := 0
	fail := 2
	defer command.Fake(func(c command.Command) command.Result {
		if c.Args[1] == "push" {
			pushes++
			if pushes <= fail {
				return command.Result{ExitCode: 1, Output: "rejected"}
			}
		}
		return command.Result{}
	})()
	g := Git{Dir: ".", Wait: time.Millisecond}
	if err := g.Push(context.Background(), "main", 3); err != nil || pushes != 3 {
		t.Errorf("third push: %v after %d", err, pushes)
	}
	pushes, fail = 0, 10
	if err := g.Push(context.Background(), "main", 2); err == nil || !strings.Contains(err.Error(), "failed 2 times") {
		t.Errorf("gives up: %v", err)
	}
}

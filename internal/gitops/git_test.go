package gitops

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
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

func TestClone(t *testing.T) {
	ctx := context.Background()
	origin, _ := repo(t)
	dir := filepath.Join(t.TempDir(), "gitops")
	g, err := Clone(ctx, origin, "", "main", dir, "x-access-token", "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(g.Dir, "values.yaml")); err != nil {
		t.Fatal(err)
	}
	if url := sh(t, dir, "git", "remote", "get-url", "origin"); strings.Contains(url, "secret") {
		t.Errorf("the token is in the URL: %s", url)
	}
	// A push from the clone works: the clone carries what it needs.
	setTag(t, dir, "api", "c")
	if _, err := (Git{Dir: dir, Author: me}).Commit(ctx, "values.yaml", "c"); err != nil {
		t.Fatal(err)
	}
	if err := (Git{Dir: dir, Author: me}).Push(ctx, "main", 1); err != nil {
		t.Fatal(err)
	}
	_, err = Clone(ctx, origin, "", "nope", filepath.Join(t.TempDir(), "x"), "u", "secret-token")
	if err == nil || strings.Contains(err.Error(), "secret-token") || !strings.Contains(err.Error(), "nope") {
		t.Errorf("a missing branch: %v", err)
	}
}

// TestClone_OverHTTP clones from a server, as from GitHub or GitLab: git
// sends the token as one Authorization header, never two (a host refuses a
// duplicate), and never in the URL.
func TestClone_OverHTTP(t *testing.T) {
	repo(t) // git, configured for tests
	var auths [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Values("Authorization"))
		http.Error(w, "no repository here", http.StatusNotFound)
	}))
	defer srv.Close()
	_, err := Clone(context.Background(), srv.URL+"/acme/gitops.git", "", "main", filepath.Join(t.TempDir(), "x"), "x-access-token", "secret-token")
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("err = %v", err)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:secret-token"))
	if len(auths) == 0 {
		t.Fatal("git asked nothing")
	}
	for _, got := range auths {
		if len(got) != 1 || got[0] != want {
			t.Errorf("Authorization headers %q, want one %q", got, want)
		}
	}
}

func TestRepoURL(t *testing.T) {
	for in, want := range map[string]string{
		"acme/gitops":                    "https://github.com/acme/gitops.git",
		"acme/gitops.git":                "https://github.com/acme/gitops.git",
		"https://gitlab.com/acme/gitops": "https://gitlab.com/acme/gitops",
		"git@github.com:acme/gitops.git": "git@github.com:acme/gitops.git",
	} {
		if got := RepoURL(in, ""); got != want {
			t.Errorf("RepoURL(%s) = %s; want %s", in, got, want)
		}
	}
	if got := RepoURL("acme/gitops", "gitlab.example"); got != "https://gitlab.example/acme/gitops.git" {
		t.Errorf("host: %s", got)
	}
}

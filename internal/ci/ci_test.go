package ci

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

	"github.com/rollwright/waas/internal/command"
	"github.com/rollwright/waas/internal/env"
)

func vars(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestNew(t *testing.T) {
	gh := vars(map[string]string{"GITHUB_ACTIONS": "true"})
	for _, tc := range []struct {
		name   string
		getenv func(string) string
		want   string
	}{
		{"", gh, GitHubName},
		{"", vars(nil), PlainName},
		{PlainName, gh, PlainName},
		{GitHubName, vars(nil), GitHubName},
		{"", vars(map[string]string{"GITLAB_CI": "true"}), GitLabName},
		{GitLabName, gh, GitLabName},
	} {
		c, err := New(tc.name, tc.getenv, nil)
		if err != nil || c.Name() != tc.want {
			t.Errorf("New(%q) = %v, %v; want %s", tc.name, c, err, tc.want)
		}
	}
	if _, err := New("jenkins", vars(nil), nil); err == nil {
		t.Error("an unknown CI is an error")
	}
}

func TestGitHub(t *testing.T) {
	dir := t.TempDir()
	out, summary := filepath.Join(dir, "out"), filepath.Join(dir, "summary")
	g := GitHub{Getenv: vars(map[string]string{
		"GITHUB_REPOSITORY": "acme/shop", "GITHUB_REF_NAME": "dev", "GITHUB_SHA": "abc", "GITHUB_RUN_NUMBER": "7",
		"GITHUB_OUTPUT": out, "GITHUB_STEP_SUMMARY": summary,
	})}
	if g.Repository() != "shop" || g.Branch() != "dev" || g.Commit() != "abc" || g.Run() != "7" {
		t.Errorf("run: %s %s %s %s", g.Repository(), g.Branch(), g.Commit(), g.Run())
	}
	if err := g.Output([2]string{"a", "one\ntwo"}); err != nil {
		t.Fatal(err)
	}
	if err := g.Summary("## Hi"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	if lines := strings.Split(string(raw), "\n"); len(lines) < 4 || !strings.HasPrefix(lines[0], "a<<WAAS_") || lines[1] != "one" || lines[2] != "two" {
		t.Errorf("output file:\n%s", raw)
	}
	if raw, _ := os.ReadFile(summary); string(raw) != "## Hi\n" {
		t.Errorf("summary: %q", raw)
	}
	// Without the files, nothing is written.
	none := GitHub{Getenv: vars(nil)}
	if err := none.Output([2]string{"a", "b"}); err != nil || none.Summary("x") != nil {
		t.Error("no files: no error")
	}
}

func TestGitLab(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "waas.env")
	var summary bytes.Buffer
	g := GitLab{Out: &summary, Getenv: vars(map[string]string{
		"CI_PROJECT_NAME": "shop", "CI_PROJECT_PATH": "acme/team/shop", "CI_COMMIT_REF_NAME": "dev",
		"CI_COMMIT_SHA": "abc", "CI_PIPELINE_IID": "7", "WAAS_OUTPUT": out,
	})}
	if g.Repository() != "shop" || g.Slug() != "acme/team/shop" || g.Branch() != "dev" || g.Commit() != "abc" || g.Run() != "7" {
		t.Errorf("run: %s %s %s %s %s", g.Repository(), g.Slug(), g.Branch(), g.Commit(), g.Run())
	}
	if err := g.Output([2]string{"no-changes", "true"}, [2]string{"services", `[{"name":"api"}]`}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(out); string(raw) != "WAAS_NO_CHANGES=true\nWAAS_SERVICES=[{\"name\":\"api\"}]\n" {
		t.Errorf("dotenv:\n%s", raw)
	}
	if err := g.Output([2]string{"a", "one\ntwo"}); err == nil {
		t.Error("a newline in a dotenv value: no error")
	}
	if err := g.Summary("## Hi"); err != nil || summary.String() != "## Hi\n" {
		t.Errorf("summary %q, %v", summary.String(), err)
	}
	// Without WAAS_OUTPUT, outputs go nowhere.
	if err := (GitLab{Getenv: vars(nil)}).Output([2]string{"a", "b"}); err != nil {
		t.Error(err)
	}
}

func TestPlain(t *testing.T) {
	calls := 0
	restore := command.Fake(func(c command.Command) command.Result {
		calls++
		switch strings.Join(c.Args, " ") {
		case "git rev-parse --show-toplevel":
			return command.Result{Stdout: "/src/shop\n"}
		case "git rev-parse --abbrev-ref HEAD":
			return command.Result{Stdout: "feature\n"}
		case "git rev-parse HEAD":
			return command.Result{Stdout: "abc123\n"}
		case "git remote get-url origin":
			return command.Result{Stdout: "git@github.com:acme/shop.git\n"}
		case "git log -1 --format=%B":
			return command.Result{Stdout: "Fix it\n\nBody\n"}
		case "git config user.name":
			return command.Result{Stdout: "Dev\n"}
		}
		return command.Result{ExitCode: 128}
	})
	var out bytes.Buffer
	p := &Plain{Getenv: vars(map[string]string{"WAAS_BRANCH": "main", "WAAS_RUN": "3", "WAAS_RUN_URL": "https://ci/3"}), Out: &out}
	if p.Repository() != "shop" || p.Branch() != "main" || p.Commit() != "abc123" || p.Run() != "3" {
		t.Errorf("run: %s %s %s %s", p.Repository(), p.Branch(), p.Commit(), p.Run())
	}
	if p.Slug() != "acme/shop" {
		t.Errorf("slug %q", p.Slug())
	}
	if e := p.Event(); e != (Event{Actor: "Dev", Message: "Fix it\n\nBody", URL: "https://ci/3"}) {
		t.Errorf("event %+v", e)
	}
	if calls != 6 {
		t.Errorf("git asked %d times, want once each", calls)
	}
	if err := p.Output([2]string{"a", "b"}); err != nil {
		t.Error(err)
	}
	if err := p.Summary("## Plan"); err != nil || out.String() != "## Plan\n" {
		t.Errorf("summary: %q, %v", out.String(), err)
	}

	restore()

	// Outside git, and on a detached HEAD, what git can't say is "".
	defer command.Fake(func(c command.Command) command.Result {
		if strings.Join(c.Args, " ") == "git rev-parse --abbrev-ref HEAD" {
			return command.Result{Stdout: "HEAD\n"}
		}
		return command.Result{ExitCode: 128, Stderr: "not a git repository"}
	})()
	detached := &Plain{Getenv: vars(nil)}
	if detached.Repository() != "" || detached.Branch() != "" || detached.Commit() != "" {
		t.Errorf("detached: %q %q %q", detached.Repository(), detached.Branch(), detached.Commit())
	}
}

func TestSlugOf(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/acme/shop.git": "acme/shop",
		"https://github.com/acme/shop":     "acme/shop",
		"git@github.com:acme/shop.git":     "acme/shop",
		"ssh://git@gitlab.com/g/sub/x.git": "sub/x",
		"/srv/repos/shop":                  "repos/shop",
		"shop":                             "",
	} {
		if got := slugOf(url); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
	g := GitHub{Getenv: vars(map[string]string{"GITHUB_REPOSITORY": "acme/shop"})}
	if g.Slug() != "acme/shop" {
		t.Errorf("github slug %q", g.Slug())
	}
}

func TestIDToken(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer req" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"value":"jwt-for-`+r.URL.Query().Get("audience")+`"}`)
	}))
	defer srv.Close()
	g := GitHub{Getenv: vars(map[string]string{"ACTIONS_ID_TOKEN_REQUEST_URL": srv.URL + "/token?api-version=2.0", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "req"})}
	if tok, err := g.IDToken(ctx, "vault"); err != nil || tok != "jwt-for-vault" {
		t.Errorf("github: %q, %v", tok, err)
	}
	if _, err := (GitHub{Getenv: vars(nil)}).IDToken(ctx, ""); err == nil || !strings.Contains(err.Error(), "id-token: write") {
		t.Errorf("github without the permission: %v", err)
	}
	for _, c := range []Context{GitLab{Getenv: vars(map[string]string{env.IDToken: "gl"})}, &Plain{Getenv: vars(map[string]string{env.IDToken: "gl"})}} {
		if tok, err := c.IDToken(ctx, ""); err != nil || tok != "gl" {
			t.Errorf("%s: %q, %v", c.Name(), tok, err)
		}
	}
	if _, err := (GitLab{Getenv: vars(nil)}).IDToken(ctx, ""); err == nil || !strings.Contains(err.Error(), env.IDToken) {
		t.Errorf("gitlab without it: %v", err)
	}
}

func TestSetEnv(t *testing.T) {
	file := filepath.Join(t.TempDir(), "env")
	var masks bytes.Buffer
	g := GitHub{Commands: &masks, Getenv: vars(map[string]string{"GITHUB_ENV": file})}
	set, err := g.SetEnv([][2]string{{"GIT_TOKEN", "tok"}, {"KEY", "line1\nline2"}, {"WAAS_API_URL", "https://waas.example.com"}},
		[]string{"WAAS_API_URL"})
	if err != nil || !set {
		t.Fatal(set, err)
	}
	if masks.String() != "::add-mask::tok\n::add-mask::line1\n::add-mask::line2\n" {
		t.Errorf("masks:\n%s", masks.String())
	}
	raw, _ := os.ReadFile(file)
	if !strings.HasPrefix(string(raw), "GIT_TOKEN<<WAAS_") || !strings.Contains(string(raw), "\nline1\nline2\n") ||
		!strings.Contains(string(raw), "\nhttps://waas.example.com\n") {
		t.Errorf("GITHUB_ENV:\n%s", raw)
	}
	for _, c := range []Context{GitLab{}, &Plain{}} {
		if set, err := c.SetEnv([][2]string{{"A", "b"}}, nil); set || err != nil {
			t.Errorf("%s: %v, %v", c.Name(), set, err)
		}
	}
}

// By default the masks go to stderr: stdout is the command's output, such
// as plan's JSON, and a mask there would carry the secret into it.
func TestSetEnv_MasksOnStderr(t *testing.T) {
	read := func(f **os.File) func() string {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := *f
		*f = w
		return func() string {
			*f = old
			_ = w.Close()
			b, _ := io.ReadAll(r)
			return string(b)
		}
	}
	stdout, stderr := read(&os.Stdout), read(&os.Stderr)
	g := GitHub{Getenv: vars(map[string]string{"GITHUB_ENV": filepath.Join(t.TempDir(), "env")})}
	_, err := g.SetEnv([][2]string{{"GIT_TOKEN", "tok"}}, nil)
	out, errOut := stdout(), stderr()
	if err != nil {
		t.Fatal(err)
	}
	if out != "" || errOut != "::add-mask::tok\n" {
		t.Errorf("stdout %q, stderr %q; want the mask on stderr alone", out, errOut)
	}
}

func TestEvent(t *testing.T) {
	payload := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(payload, []byte(`{"head_commit":{"message":"Merge pull request #1\n\nFix"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	g := GitHub{Getenv: vars(map[string]string{"GITHUB_ACTOR": "dev", "GITHUB_RUN_ID": "99", "GITHUB_REPOSITORY": "acme/shop",
		"GITHUB_SERVER_URL": "https://github.com", "GITHUB_EVENT_PATH": payload, "GITHUB_SHA": "abc"})}
	want := Event{Actor: "dev", Message: "Merge pull request #1\n\nFix", RunID: "99", URL: "https://github.com/acme/shop/actions/runs/99",
		CommitURL: "https://github.com/acme/shop/commit/abc"}
	if e := g.Event(); e != want {
		t.Errorf("github %+v", e)
	}
	if e := (GitHub{Getenv: vars(nil)}).Event(); e != (Event{}) {
		t.Errorf("github, nothing set: %+v", e)
	}
	l := GitLab{Getenv: vars(map[string]string{"GITLAB_USER_LOGIN": "dev", "CI_COMMIT_MESSAGE": "Fix", "CI_PIPELINE_ID": "7",
		"CI_PIPELINE_URL": "https://gitlab.com/acme/shop/-/pipelines/7", "CI_PROJECT_URL": "https://gitlab.com/acme/shop", "CI_COMMIT_SHA": "abc"})}
	if e := l.Event(); e != (Event{Actor: "dev", Message: "Fix", RunID: "7", URL: "https://gitlab.com/acme/shop/-/pipelines/7",
		CommitURL: "https://gitlab.com/acme/shop/-/commit/abc"}) {
		t.Errorf("gitlab %+v", e)
	}
}

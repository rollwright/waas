package ci

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestNew(t *testing.T) {
	gh := env(map[string]string{"GITHUB_ACTIONS": "true"})
	for _, tc := range []struct {
		name   string
		getenv func(string) string
		want   string
	}{
		{"", gh, GitHubName},
		{"", env(nil), PlainName},
		{PlainName, gh, PlainName},
		{GitHubName, env(nil), GitHubName},
	} {
		c, err := New(tc.name, tc.getenv, nil)
		if err != nil || c.Name() != tc.want {
			t.Errorf("New(%q) = %v, %v; want %s", tc.name, c, err, tc.want)
		}
	}
	if _, err := New("jenkins", env(nil), nil); err == nil {
		t.Error("an unknown CI is an error")
	}
}

func TestGitHub(t *testing.T) {
	dir := t.TempDir()
	out, summary := filepath.Join(dir, "out"), filepath.Join(dir, "summary")
	g := GitHub{Getenv: env(map[string]string{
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
	none := GitHub{Getenv: env(nil)}
	if err := none.Output([2]string{"a", "b"}); err != nil || none.Summary("x") != nil {
		t.Error("no files: no error")
	}
}

func TestPlain(t *testing.T) {
	calls := 0
	git := func(args ...string) (string, error) {
		calls++
		switch strings.Join(args, " ") {
		case "rev-parse --show-toplevel":
			return "/src/shop", nil
		case "rev-parse --abbrev-ref HEAD":
			return "feature", nil
		case "rev-parse HEAD":
			return "abc123", nil
		}
		return "", errors.New("unknown")
	}
	var out bytes.Buffer
	p := &Plain{Getenv: env(map[string]string{"WAAS_BRANCH": "main", "WAAS_RUN": "3"}), Out: &out, Git: git}
	if p.Repository() != "shop" || p.Branch() != "main" || p.Commit() != "abc123" || p.Run() != "3" {
		t.Errorf("run: %s %s %s %s", p.Repository(), p.Branch(), p.Commit(), p.Run())
	}
	if calls != 3 {
		t.Errorf("git asked %d times, want once each", calls)
	}
	if err := p.Output([2]string{"a", "b"}); err != nil {
		t.Error(err)
	}
	if err := p.Summary("## Plan"); err != nil || out.String() != "## Plan\n" {
		t.Errorf("summary: %q, %v", out.String(), err)
	}

	// Outside git, and on a detached HEAD, what git can't say is "".
	detached := &Plain{Getenv: env(nil), Git: func(args ...string) (string, error) {
		if args[len(args)-1] == "HEAD" && len(args) == 3 {
			return "HEAD", nil
		}
		return "", errors.New("not a git repository")
	}}
	if detached.Repository() != "" || detached.Branch() != "" || detached.Commit() != "" {
		t.Errorf("detached: %q %q %q", detached.Repository(), detached.Branch(), detached.Commit())
	}
}

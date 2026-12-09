package ci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestMergedMessage(t *testing.T) {
	for msg, want := range map[string]bool{
		"Merge pull request #12 from acme/feature\n\nAdd x": true,
		"Add x (#12)\n\n* commit one":                       true,
		"Add x (#12)":                                       true,
		"Merge branch 'feature' into 'main'\n\nAdd x\n\nSee merge request acme/shop!7": true,
		"Add x": false,
		"Fix the #12 issue (see #12) and more\nnot (#3)": false,
		"Merge branch 'main' into dev":                   false,
		"":                                               false,
	} {
		if got := MergedMessage(msg); got != want {
			t.Errorf("MergedMessage(%q) = %t, want %t", msg, got, want)
		}
	}
}

func getenv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestGitHub_Merged(t *testing.T) {
	const sha = "abc123"
	var status int
	var body, path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	vars := map[string]string{"GITHUB_API_URL": srv.URL, "GITHUB_REPOSITORY": "acme/shop", "GITHUB_SHA": sha, "WAAS_GITHUB_TOKEN": "t"}
	g := GitHub{Getenv: getenv(vars)}
	for name, tc := range map[string]struct {
		status int
		body   string
		want   bool
	}{
		"merged as this commit":        {200, `[{"merged_at": "2026-12-09T10:00:00Z", "merge_commit_sha": "abc123"}]`, true},
		"a pull request still open":    {200, `[{"merged_at": null, "merge_commit_sha": "abc123"}]`, false},
		"merged as another commit":     {200, `[{"merged_at": "2026-12-09T10:00:00Z", "merge_commit_sha": "def456"}]`, false},
		"no pull request":              {200, `[]`, false},
		"no pull-requests permission:": {403, `{}`, false},
	} {
		status, body = tc.status, tc.body
		got, err := g.Merged(context.Background())
		if err != nil || got != tc.want {
			t.Errorf("%s: %t, %v; want %t", name, got, err, tc.want)
		}
	}
	status, body = 200, "[]"
	_, _ = g.Merged(context.Background())
	if path != "/repos/acme/shop/commits/abc123/pulls" || auth != "Bearer t" {
		t.Errorf("asked %s with %q", path, auth)
	}
	status, body = 500, ""
	if _, err := g.Merged(context.Background()); err == nil {
		t.Error("a failing API is an error")
	}

	// Without the token, or refused, the commit's message decides.
	event := t.TempDir() + "/event.json"
	if err := os.WriteFile(event, []byte(`{"head_commit": {"message": "Merge pull request #4 from acme/x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	vars["GITHUB_EVENT_PATH"] = event
	status = 403
	if got, err := g.Merged(context.Background()); err != nil || !got {
		t.Errorf("refused, a merge commit's message: %t, %v", got, err)
	}
	vars["WAAS_GITHUB_TOKEN"] = ""
	if got, err := g.Merged(context.Background()); err != nil || !got {
		t.Errorf("no token, a merge commit's message: %t, %v", got, err)
	}
}

func TestGitLab_Merged(t *testing.T) {
	var path, token string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, token = r.URL.Path, r.Header.Get("PRIVATE-TOKEN")
		_, _ = w.Write([]byte(`[{"state": "merged", "sha": "head", "merge_commit_sha": "m", "squash_commit_sha": "s"}, {"state": "opened", "sha": "open"}]`))
	}))
	defer srv.Close()
	vars := map[string]string{"CI_API_V4_URL": srv.URL, "CI_PROJECT_ID": "7", "WAAS_GITLAB_TOKEN": "t"}
	g := GitLab{Getenv: getenv(vars)}
	for sha, want := range map[string]bool{"m": true, "s": true, "head": true, "open": false, "other": false} {
		vars["CI_COMMIT_SHA"] = sha
		if got, err := g.Merged(context.Background()); err != nil || got != want {
			t.Errorf("%s: %t, %v; want %t", sha, got, err, want)
		}
	}
	vars["CI_COMMIT_SHA"] = "other"
	_, _ = g.Merged(context.Background())
	if path != "/projects/7/repository/commits/other/merge_requests" || token != "t" {
		t.Errorf("asked %s with %q", path, token)
	}
	vars["WAAS_GITLAB_TOKEN"], vars["CI_COMMIT_MESSAGE"] = "", "Merge branch 'x' into 'main'\n\nSee merge request acme/shop!3"
	if got, err := g.Merged(context.Background()); err != nil || !got {
		t.Errorf("no token, a merge commit's message: %t, %v", got, err)
	}
}

func TestPlain_Merged(t *testing.T) {
	p := &Plain{Getenv: getenv(map[string]string{"WAAS_COMMIT_MESSAGE": "Add x (#9)", "WAAS_ACTOR": "a"})}
	if got, err := p.Merged(context.Background()); err != nil || !got {
		t.Errorf("a squashed pull request's message: %t, %v", got, err)
	}
}

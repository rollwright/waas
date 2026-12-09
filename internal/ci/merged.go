package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/env"
)

// mergeMessages are the messages a forge gives the commit a merged pull or
// merge request makes, read where the forge can't be asked: GitHub's merge
// commit, GitHub's squash (its title, then " (#N)"), and GitLab's merge
// commit.
var mergeMessages = []*regexp.Regexp{
	regexp.MustCompile(`\AMerge pull request #\d+`),
	regexp.MustCompile(`\A[^\n]*\(#\d+\)[ \t]*(\n|\z)`),
	regexp.MustCompile(`(?m)^See merge request \S+!\d+`),
}

// MergedMessage says whether message is one a merged pull or merge
// request's commit gets by default.
func MergedMessage(message string) bool {
	for _, re := range mergeMessages {
		if re.MatchString(message) {
			return true
		}
	}
	return false
}

// Merged asks GitHub's API (GITHUB_API_URL) for the pull requests of the
// commit, with WAAS_GITHUB_TOKEN: one merged as this commit is. Without the
// token, or when the token may not list pull requests (403, 404: the job
// lacks pull-requests: read), the commit's message is read (MergedMessage).
func (g GitHub) Merged(ctx context.Context) (bool, error) {
	token, sha := g.env(env.GitHubToken), g.Commit()
	if token == "" || sha == "" {
		return MergedMessage(g.Event().Message), nil
	}
	api := g.env("GITHUB_API_URL")
	if api == "" {
		api = "https://api.github.com"
	}
	var pulls []struct {
		MergedAt       *string `json:"merged_at"`
		MergeCommitSHA string  `json:"merge_commit_sha"`
	}
	u := fmt.Sprintf("%s/repos/%s/commits/%s/pulls", strings.TrimSuffix(api, "/"), g.Slug(), url.PathEscape(sha))
	status, err := getJSON(ctx, g.Client, u, map[string]string{"Authorization": "Bearer " + token, "Accept": "application/vnd.github+json"}, &pulls)
	if status == http.StatusForbidden || status == http.StatusNotFound {
		return MergedMessage(g.Event().Message), nil
	}
	if err != nil {
		return false, err
	}
	for _, p := range pulls {
		if p.MergedAt != nil && p.MergeCommitSHA == sha {
			return true, nil
		}
	}
	return false, nil
}

// Merged asks GitLab's API (CI_API_V4_URL) for the merge requests of the
// commit, with WAAS_GITLAB_TOKEN: one merged as this commit is (its merge,
// squash or, fast-forwarded, its head commit). Without the token, the
// commit's message is read (MergedMessage).
func (g GitLab) Merged(ctx context.Context) (bool, error) {
	token, sha, api := g.env(env.GitLabToken), g.Commit(), g.env("CI_API_V4_URL")
	if token == "" || sha == "" || api == "" {
		return MergedMessage(g.Event().Message), nil
	}
	var mrs []struct {
		State           string `json:"state"`
		SHA             string `json:"sha"`
		MergeCommitSHA  string `json:"merge_commit_sha"`
		SquashCommitSHA string `json:"squash_commit_sha"`
	}
	u := fmt.Sprintf("%s/projects/%s/repository/commits/%s/merge_requests",
		strings.TrimSuffix(api, "/"), url.PathEscape(g.env("CI_PROJECT_ID")), url.PathEscape(sha))
	if _, err := getJSON(ctx, nil, u, map[string]string{"PRIVATE-TOKEN": token}, &mrs); err != nil {
		return false, err
	}
	for _, m := range mrs {
		if m.State == "merged" && (m.MergeCommitSHA == sha || m.SquashCommitSHA == sha || m.SHA == sha) {
			return true, nil
		}
	}
	return false, nil
}

// Merged reads the commit's message (MergedMessage): outside a forge's CI
// there is no API to ask.
func (p *Plain) Merged(context.Context) (bool, error) {
	return MergedMessage(p.Event().Message), nil
}

// getJSON GETs u into v, with header, and the status it was answered with.
// client nil is one with a 30-second timeout.
func getJSON(ctx context.Context, client *http.Client, u string, header map[string]string, v any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	for k, val := range header {
		req.Header.Set(k, val)
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(v)
}

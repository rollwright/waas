package ci

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"slices"
	"strings"
)

// GitHubName names GitHub Actions.
const GitHubName = "github"

// GitHub is GitHub Actions: the run from GITHUB_REPOSITORY, GITHUB_REF_NAME,
// GITHUB_SHA and GITHUB_RUN_NUMBER; outputs to GITHUB_OUTPUT and the summary
// to GITHUB_STEP_SUMMARY. Either file unset, writing it does nothing.
type GitHub struct {
	Getenv func(string) string
	// Commands gets the workflow commands (masks); nil is os.Stderr, which
	// the runner reads them from too: stdout is a command's output, such as
	// plan's JSON, and a mask there would carry the secret into it.
	Commands io.Writer
	// Client asks for the OIDC token; nil is http.DefaultClient.
	Client *http.Client
}

var _ Context = GitHub{}

func (g GitHub) env(key string) string {
	if g.Getenv == nil {
		return os.Getenv(key)
	}
	return g.Getenv(key)
}

func (GitHub) Name() string { return GitHubName }

// Repository is GITHUB_REPOSITORY without its owner.
func (g GitHub) Repository() string {
	full := g.env("GITHUB_REPOSITORY")
	return full[strings.LastIndex(full, "/")+1:]
}

// Slug is GITHUB_REPOSITORY, owner/name.
func (g GitHub) Slug() string { return g.env("GITHUB_REPOSITORY") }

func (g GitHub) Branch() string { return g.env("GITHUB_REF_NAME") }
func (g GitHub) Commit() string { return g.env("GITHUB_SHA") }
func (g GitHub) Run() string    { return g.env("GITHUB_RUN_NUMBER") }

// Event is GITHUB_ACTOR, the head commit's message from the event payload
// (GITHUB_EVENT_PATH; "" for an event without one), GITHUB_RUN_ID, and the
// run's and the commit's pages.
func (g GitHub) Event() Event {
	e := Event{Actor: g.env("GITHUB_ACTOR"), RunID: g.env("GITHUB_RUN_ID")}
	if server, slug := g.env("GITHUB_SERVER_URL"), g.Slug(); server != "" && slug != "" {
		if e.RunID != "" {
			e.URL = server + "/" + slug + "/actions/runs/" + e.RunID
		}
		if sha := g.Commit(); sha != "" {
			e.CommitURL = server + "/" + slug + "/commit/" + sha
		}
	}
	if path := g.env("GITHUB_EVENT_PATH"); path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var payload struct {
				HeadCommit struct {
					Message string `json:"message"`
				} `json:"head_commit"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				e.Message = payload.HeadCommit.Message
			}
		}
	}
	return e
}

// Output writes each value as a delimited block, so it may hold newlines.
func (g GitHub) Output(values ...[2]string) error {
	path := g.env("GITHUB_OUTPUT")
	if path == "" {
		return nil
	}
	var b strings.Builder
	for _, kv := range values {
		delim := delimiter()
		fmt.Fprintf(&b, "%s<<%s\n%s\n%s\n", kv[0], delim, kv[1], delim)
	}
	return appendTo(path, b.String())
}

func (g GitHub) Summary(markdown string) error {
	path := g.env("GITHUB_STEP_SUMMARY")
	if path == "" {
		return nil
	}
	return appendTo(path, markdown+"\n")
}

func appendTo(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func delimiter() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "WAAS_" + hex.EncodeToString(b)
}

// IDToken asks the job's token service, which needs id-token: write.
func (g GitHub) IDToken(ctx context.Context, audience string) (string, error) {
	url, bearer := g.env("ACTIONS_ID_TOKEN_REQUEST_URL"), g.env("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	if url == "" || bearer == "" {
		return "", errors.New("no OIDC token: the job needs permissions: id-token: write")
	}
	if audience != "" {
		url += "&audience=" + neturl.QueryEscape(audience)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	client := g.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("asking for the OIDC token: %w", err)
	}
	defer resp.Body.Close()
	var body struct {
		Value string `json:"value"`
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("asking for the OIDC token: %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Value == "" {
		return "", fmt.Errorf("the OIDC token response holds no token: %v", err)
	}
	return body.Value, nil
}

// SetEnv masks every line of each value but those named in visible, then
// appends them all to GITHUB_ENV.
func (g GitHub) SetEnv(values [][2]string, visible []string) (bool, error) {
	path := g.env("GITHUB_ENV")
	if path == "" {
		return false, nil
	}
	out := g.Commands
	if out == nil {
		out = os.Stderr
	}
	var b strings.Builder
	for _, kv := range values {
		for _, line := range strings.Split(kv[1], "\n") {
			if strings.TrimSpace(line) != "" && !slices.Contains(visible, kv[0]) {
				fmt.Fprintf(out, "::add-mask::%s\n", line)
			}
		}
		delim := delimiter()
		fmt.Fprintf(&b, "%s<<%s\n%s\n%s\n", kv[0], delim, kv[1], delim)
	}
	return true, appendTo(path, b.String())
}

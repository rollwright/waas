// Package ci is the CI system a command runs in: what it says about the run
// (repository, branch, commit, run number) and where a command reports
// (outputs and summary). Nothing outside this package reads a CI's
// environment.
//
// GitHub Actions is detected from GITHUB_ACTIONS, GitLab CI/CD from
// GITLAB_CI. Anything else is plain:
// WAAS_REPOSITORY, WAAS_SLUG, WAAS_BRANCH, WAAS_COMMIT and WAAS_RUN, falling
// back to git, with no outputs and the summary printed.
package ci

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

// Context is the CI a command runs in.
type Context interface {
	// Name is the CI's name: github, gitlab or plain.
	Name() string
	// Repository is the repository's name, without its owner; "" unknown.
	Repository() string
	// Slug is the repository's owner/name; "" unknown.
	Slug() string
	// Branch is the branch the run is for; "" unknown.
	Branch() string
	// Commit is the commit the run is for; "" unknown.
	Commit() string
	// Run is the run's number; "" unknown.
	Run() string
	// Event is who started the run and where it is, for notices and records.
	Event() Event
	// Output sets the step's outputs, in order. A value may hold any text.
	Output(values ...[2]string) error
	// Summary adds markdown to the run's summary.
	Summary(markdown string) error
	// IDToken is the run's OIDC token for audience ("" is the CI's default
	// audience), for signing in to Vault or a cloud without a stored secret.
	IDToken(ctx context.Context, audience string) (string, error)
	// Merged says whether the run's commit is the one a merged pull or
	// merge request made: asked of the forge where it can be, else read
	// from the commit's message.
	Merged(ctx context.Context) (bool, error)
	// SetEnv makes values environment variables for the steps after this
	// one, each masked in the log but those named in visible: addresses,
	// not secrets, shown where they're printed. set is false when this CI
	// can't: the caller hands them over itself.
	SetEnv(values [][2]string, visible []string) (set bool, err error)
}

// Event is who started a run and where to see it; a field "" is unknown.
type Event struct {
	// Actor is who started the run: a user's login.
	Actor string
	// Message is the commit's message.
	Message string
	// RunID is the CI's id of the run, unique across the CI.
	RunID string
	// URL is the run's page.
	URL string
	// CommitURL is the commit's page.
	CommitURL string
}

// Names are the CIs New knows.
var Names = []string{GitHubName, GitLabName, PlainName}

// New is the CI named name, or the one Detect finds when name is "".
// getenv reads the environment (os.Getenv); out gets a plain summary.
func New(name string, getenv func(string) string, out io.Writer) (Context, error) {
	switch name {
	case "":
		return Detect(getenv, out), nil
	case GitHubName:
		return GitHub{Getenv: getenv}, nil
	case GitLabName:
		return GitLab{Getenv: getenv, Out: out}, nil
	case PlainName:
		return &Plain{Getenv: getenv, Out: out}, nil
	}
	return nil, fmt.Errorf("unknown CI %q: use %s", name, strings.Join(Names, ", "))
}

// Detect is GitHub Actions when GITHUB_ACTIONS is "true", GitLab when
// GITLAB_CI is, else plain.
func Detect(getenv func(string) string, out io.Writer) Context {
	if getenv == nil {
		getenv = os.Getenv
	}
	if getenv("GITHUB_ACTIONS") == "true" {
		return GitHub{Getenv: getenv}
	}
	if getenv("GITLAB_CI") == "true" {
		return GitLab{Getenv: getenv, Out: out}
	}
	return &Plain{Getenv: getenv, Out: out}
}

// DefaultAPIAudience is the audience of the OIDC token sent to the WaaS
// API, and the one the WaaS UI expects, unless both are told otherwise.
const DefaultAPIAudience = "waas-ui"

// ApiToken is what the WaaS API is signed in with: key when there is one;
// else an OIDC token, the one given in apiIdToken ($WAAS_API_ID_TOKEN) or
// one the CI issues for audience (default DefaultAPIAudience).
func ApiToken(ctx context.Context, c Context, key, apiIdToken, audience string) (string, error) {
	if key != "" {
		return key, nil
	}
	if apiIdToken != "" {
		return apiIdToken, nil
	}
	if audience == "" {
		audience = DefaultAPIAudience
	}
	t, err := c.IDToken(ctx, audience)
	if err != nil {
		return "", fmt.Errorf("recording the delivery: no API key, and %w", err)
	}
	return t, nil
}

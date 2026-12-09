package ci

import (
	"github.com/rollwright/waas/internal/env"

	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

// GitLabName names GitLab CI/CD.
const GitLabName = "gitlab"

// GitLab is GitLab CI/CD: the run from CI_PROJECT_NAME, CI_PROJECT_PATH,
// CI_COMMIT_REF_NAME, CI_COMMIT_SHA and CI_PIPELINE_IID.
//
// GitLab has no step outputs: a job passes values on in a dotenv report.
// Outputs are appended to the file WAAS_OUTPUT names, which the job declares
// as artifacts:reports:dotenv, each as WAAS_<NAME> (no-changes is
// WAAS_NO_CHANGES), so later jobs read them as variables. WAAS_OUTPUT unset,
// outputs go nowhere. GitLab has no run summary either: it is printed to Out.
type GitLab struct {
	Getenv func(string) string
	Out    io.Writer
}

var _ Context = GitLab{}

func (g GitLab) env(key string) string {
	if g.Getenv == nil {
		return os.Getenv(key)
	}
	return g.Getenv(key)
}

func (GitLab) Name() string { return GitLabName }

func (g GitLab) Repository() string { return g.env("CI_PROJECT_NAME") }

// Slug is CI_PROJECT_PATH: group/name, with any subgroups.
func (g GitLab) Slug() string   { return g.env("CI_PROJECT_PATH") }
func (g GitLab) Branch() string { return g.env("CI_COMMIT_REF_NAME") }
func (g GitLab) Commit() string { return g.env("CI_COMMIT_SHA") }

// Run is CI_PIPELINE_IID, the pipeline's number in its project.
func (g GitLab) Run() string { return g.env("CI_PIPELINE_IID") }

// Event is GITLAB_USER_LOGIN, CI_COMMIT_MESSAGE, CI_PIPELINE_ID,
// CI_PIPELINE_URL, and the commit's page under CI_PROJECT_URL.
func (g GitLab) Event() Event {
	e := Event{Actor: g.env("GITLAB_USER_LOGIN"), Message: g.env("CI_COMMIT_MESSAGE"),
		RunID: g.env("CI_PIPELINE_ID"), URL: g.env("CI_PIPELINE_URL")}
	if project, sha := g.env("CI_PROJECT_URL"), g.Commit(); project != "" && sha != "" {
		e.CommitURL = project + "/-/commit/" + sha
	}
	return e
}

// Output appends KEY=value lines. A dotenv report holds one line per value,
// so a value with a newline is an error.
func (g GitLab) Output(values ...[2]string) error {
	path := g.env(env.Output)
	if path == "" {
		return nil
	}
	var b strings.Builder
	for _, kv := range values {
		if strings.ContainsAny(kv[1], "\r\n") {
			return fmt.Errorf("output %s: a GitLab dotenv value can't hold a newline", kv[0])
		}
		fmt.Fprintf(&b, "%s=%s\n", DotenvKey(kv[0]), kv[1])
	}
	return appendTo(path, b.String())
}

// DotenvKey is the variable an output named name is passed on as:
// WAAS_ and name in upper case, anything but a letter or digit an
// underscore.
func DotenvKey(name string) string {
	return "WAAS_" + strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, name)
}

func (g GitLab) Summary(markdown string) error {
	if g.Out == nil || markdown == "" {
		return nil
	}
	_, err := io.WriteString(g.Out, markdown+"\n")
	return err
}

// IDToken is $WAAS_ID_TOKEN (an id_tokens entry); the audience is the job's to declare.
func (g GitLab) IDToken(context.Context, string) (string, error) {
	if t := g.env(env.IDToken); t != "" {
		return t, nil
	}
	return "", fmt.Errorf("no OIDC token: set %s (GitLab: id_tokens)", env.IDToken)
}

// SetEnv can't: the caller hands the values over.
func (g GitLab) SetEnv([][2]string, []string) (bool, error) { return false, nil }

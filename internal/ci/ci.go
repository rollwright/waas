// Package ci is the CI system a command runs in: what it says about the run
// (repository, branch, commit, run number) and where a command reports
// (outputs and summary). Nothing outside this package reads a CI's
// environment.
//
// GitHub Actions is detected from GITHUB_ACTIONS. Anything else is plain:
// WAAS_REPOSITORY, WAAS_BRANCH, WAAS_COMMIT and WAAS_RUN, falling back to
// git, with no outputs and the summary printed.
package ci

import (
	"fmt"
	"io"
	"os"
)

// Context is the CI a command runs in.
type Context interface {
	// Name is the CI's name: github or plain.
	Name() string
	// Repository is the repository's name, without its owner; "" unknown.
	Repository() string
	// Branch is the branch the run is for; "" unknown.
	Branch() string
	// Commit is the commit the run is for; "" unknown.
	Commit() string
	// Run is the run's number; "" unknown.
	Run() string
	// Output sets the step's outputs, in order. A value may hold any text.
	Output(values ...[2]string) error
	// Summary adds markdown to the run's summary.
	Summary(markdown string) error
}

// Names are the CIs New knows.
var Names = []string{GitHubName, PlainName}

// New is the CI named name, or the one Detect finds when name is "".
// getenv reads the environment (os.Getenv); out gets a plain summary.
func New(name string, getenv func(string) string, out io.Writer) (Context, error) {
	switch name {
	case "":
		return Detect(getenv, out), nil
	case GitHubName:
		return GitHub{Getenv: getenv}, nil
	case PlainName:
		return &Plain{Getenv: getenv, Out: out}, nil
	}
	return nil, fmt.Errorf("unknown CI %q: use %s or %s", name, GitHubName, PlainName)
}

// Detect is GitHub Actions when GITHUB_ACTIONS is "true", else plain.
func Detect(getenv func(string) string, out io.Writer) Context {
	if getenv == nil {
		getenv = os.Getenv
	}
	if getenv("GITHUB_ACTIONS") == "true" {
		return GitHub{Getenv: getenv}
	}
	return &Plain{Getenv: getenv, Out: out}
}

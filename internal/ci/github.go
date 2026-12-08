package ci

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// GitHubName names GitHub Actions.
const GitHubName = "github"

// GitHub is GitHub Actions: the run from GITHUB_REPOSITORY, GITHUB_REF_NAME,
// GITHUB_SHA and GITHUB_RUN_NUMBER; outputs to GITHUB_OUTPUT and the summary
// to GITHUB_STEP_SUMMARY. Either file unset, writing it does nothing.
type GitHub struct {
	Getenv func(string) string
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

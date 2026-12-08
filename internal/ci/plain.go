package ci

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rollwright/waas/internal/command"
	"github.com/rollwright/waas/internal/env"
)

// PlainName names any CI WaaS does not know, and a laptop.
const PlainName = "plain"

// Plain is a run in a CI WaaS does not know. The run is WAAS_REPOSITORY,
// WAAS_SLUG, WAAS_BRANCH, WAAS_COMMIT and WAAS_RUN; one unset is asked of git
// in the working directory (the repository is its top directory's name, the
// slug owner/name from origin's URL), and is "" without one. Outputs go nowhere; the summary is printed to Out.
type Plain struct {
	Getenv func(string) string
	Out    io.Writer

	once sync.Once
	git  map[string]string
}

var _ Context = (*Plain)(nil)

func (p *Plain) env(key string) string {
	if p.Getenv == nil {
		return os.Getenv(key)
	}
	return p.Getenv(key)
}

func (*Plain) Name() string { return PlainName }

func (p *Plain) Repository() string { return p.or(env.Repository, "repository") }
func (p *Plain) Slug() string       { return p.or(env.Slug, "slug") }
func (p *Plain) Branch() string     { return p.or(env.Branch, "branch") }
func (p *Plain) Commit() string     { return p.or(env.Commit, "commit") }
func (p *Plain) Run() string        { return p.env(env.Run) }

// Output does nothing: outside a CI there are no step outputs.
func (*Plain) Output(...[2]string) error { return nil }

func (p *Plain) Summary(markdown string) error {
	if p.Out == nil || markdown == "" {
		return nil
	}
	_, err := io.WriteString(p.Out, markdown+"\n")
	return err
}

// or is key's value, else git's answer for what.
func (p *Plain) or(key, what string) string {
	if v := p.env(key); v != "" {
		return v
	}
	p.once.Do(p.askGit)
	return p.git[what]
}

func (p *Plain) askGit() {
	run := git
	p.git = map[string]string{}
	if top, err := run("rev-parse", "--show-toplevel"); err == nil && top != "" {
		p.git["repository"] = filepath.Base(top)
	}
	if b, err := run("rev-parse", "--abbrev-ref", "HEAD"); err == nil && b != "HEAD" {
		p.git["branch"] = b
	}
	if c, err := run("rev-parse", "HEAD"); err == nil {
		p.git["commit"] = c
	}
	if u, err := run("remote", "get-url", "origin"); err == nil {
		p.git["slug"] = slugOf(u)
	}
}

// slugOf is owner/name from a remote's URL: https://host/owner/name.git or
// git@host:owner/name.git; "" for anything else.
func slugOf(url string) string {
	url = strings.TrimSuffix(strings.TrimSuffix(url, "/"), ".git")
	if i := strings.Index(url, "://"); i >= 0 {
		url = url[i+3:]
	} else if i := strings.Index(url, ":"); i >= 0 && !strings.Contains(url[:i], "/") {
		url = url[:i] + "/" + url[i+1:]
	}
	parts := strings.Split(url, "/")
	if len(parts) < 3 {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

func git(args ...string) (string, error) {
	return command.Output(context.Background(), command.Command{Args: append([]string{"git"}, args...), Timeout: 5 * time.Second})
}

// IDToken is $WAAS_ID_TOKEN, set by hand.
func (p *Plain) IDToken(context.Context, string) (string, error) {
	if t := p.env(env.IDToken); t != "" {
		return t, nil
	}
	return "", fmt.Errorf("no OIDC token: set %s", env.IDToken)
}

// SetEnv can't: the caller hands the values over.
func (p *Plain) SetEnv([][2]string) (bool, error) { return false, nil }

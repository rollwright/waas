package ci

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// PlainName names any CI but GitHub Actions, and a laptop.
const PlainName = "plain"

// Plain is a run outside GitHub Actions. The run is WAAS_REPOSITORY,
// WAAS_BRANCH, WAAS_COMMIT and WAAS_RUN; one unset is asked of git in the
// working directory (the repository is its top directory's name), and is ""
// without one. Outputs go nowhere; the summary is printed to Out.
type Plain struct {
	Getenv func(string) string
	Out    io.Writer
	// Git runs git with args and returns its output; nil runs git.
	Git func(args ...string) (string, error)

	once sync.Once
	git  map[string]string
}

func (p *Plain) env(key string) string {
	if p.Getenv == nil {
		return os.Getenv(key)
	}
	return p.Getenv(key)
}

func (*Plain) Name() string { return PlainName }

func (p *Plain) Repository() string { return p.or("WAAS_REPOSITORY", "repository") }
func (p *Plain) Branch() string     { return p.or("WAAS_BRANCH", "branch") }
func (p *Plain) Commit() string     { return p.or("WAAS_COMMIT", "commit") }
func (p *Plain) Run() string        { return p.env("WAAS_RUN") }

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
	run := p.Git
	if run == nil {
		run = git
	}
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
}

func git(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", args...).Output()
	return strings.TrimSpace(string(out)), err
}

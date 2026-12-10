// Package config reads waas.yaml, WaaS's own settings: where the GitOps
// repository and the services file are, the registry, and how deliveries
// and notices run. The services file says what is
// delivered; this file says how WaaS runs.
//
// Each field stands for a flag of plan, deliver or notify, and fills it when
// the flag isn't given. A flag given wins, then the repository's waas.yaml
// (or --config), then the GitOps repository's, then the environment and the
// flag's default.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/strict"
)

// Names are the names Find tries, in order.
var Names = []string{"waas.yaml", "waas.yml", "waas.json"}

// Config is a waas.yaml.
type Config struct {
	GitOps   *GitOps   `yaml:"gitops" json:"gitops,omitempty"`
	Services *Services `yaml:"services" json:"services,omitempty"`
	// Registry is where images go, registry/path.
	Registry string   `yaml:"registry" json:"registry,omitempty"`
	Deliver  *Deliver `yaml:"deliver" json:"deliver,omitempty"`
	Notify   *Notify  `yaml:"notify" json:"notify,omitempty"`
}

// GitOps is the GitOps repository, and how deliveries commit to it.
type GitOps struct {
	Repo     string  `yaml:"repo" json:"repo,omitempty"`
	Host     string  `yaml:"host" json:"host,omitempty"`
	Ref      string  `yaml:"ref" json:"ref,omitempty"`
	User     string  `yaml:"user" json:"user,omitempty"`
	Author   *Author `yaml:"author" json:"author,omitempty"`
	Attempts int     `yaml:"attempts" json:"attempts,omitempty"`
}

// Author is who a delivery's commit is by.
type Author struct {
	Name  string `yaml:"name" json:"name,omitempty"`
	Email string `yaml:"email" json:"email,omitempty"`
}

// Services is where the services file is.
type Services struct {
	From    string `yaml:"from" json:"from,omitempty"`
	Dir     string `yaml:"dir" json:"dir,omitempty"`
	File    string `yaml:"file" json:"file,omitempty"`
	Catalog string `yaml:"catalog" json:"catalog,omitempty"`
}

// Deliver is how deliveries run.
type Deliver struct {
	Promote      *bool     `yaml:"promote" json:"promote,omitempty"`
	Compare      string    `yaml:"compare" json:"compare,omitempty"`
	DashboardURL string    `yaml:"dashboard_url" json:"dashboard_url,omitempty"`
	Packages     *Packages `yaml:"packages" json:"packages,omitempty"`
}

// Packages is how builds read private packages.
type Packages struct {
	GitHub       *bool    `yaml:"github" json:"github,omitempty"`
	NuGetSources []string `yaml:"nuget_sources" json:"nuget_sources,omitempty"`
	User         string   `yaml:"user" json:"user,omitempty"`
}

// Notify is how notices are sent.
type Notify struct {
	Mention string `yaml:"mention" json:"mention,omitempty"`
	Always  *bool  `yaml:"always" json:"always,omitempty"`
}

// setting is a field set, as the flag it fills: field is its path in the
// file, for messages.
type setting struct{ field, flag, value string }

// settings are the fields c sets.
func (c *Config) settings() []setting {
	var out []setting
	add := func(field, flag, value string) {
		if value != "" {
			out = append(out, setting{field, flag, value})
		}
	}
	addBool := func(field, flag string, b *bool) {
		if b != nil {
			add(field, flag, strconv.FormatBool(*b))
		}
	}
	if g := c.GitOps; g != nil {
		add("gitops.repo", "gitops-repo", g.Repo)
		add("gitops.host", "gitops-host", g.Host)
		add("gitops.ref", "git-ref", g.Ref)
		add("gitops.user", "git-user", g.User)
		if a := g.Author; a != nil {
			add("gitops.author.name", "author-name", a.Name)
			add("gitops.author.email", "author-email", a.Email)
		}
		if g.Attempts != 0 {
			add("gitops.attempts", "attempts", strconv.Itoa(g.Attempts))
		}
	}
	if s := c.Services; s != nil {
		add("services.from", "services-from", s.From)
		add("services.dir", "services-dir", s.Dir)
		add("services.file", "file", s.File)
		add("services.catalog", "catalog", s.Catalog)
	}
	add("registry", "registry", c.Registry)
	if d := c.Deliver; d != nil {
		addBool("deliver.promote", "promote", d.Promote)
		add("deliver.compare", "compare", d.Compare)
		add("deliver.dashboard_url", "dashboard-url", d.DashboardURL)
		if p := d.Packages; p != nil {
			addBool("deliver.packages.github", "github-packages", p.GitHub)
			add("deliver.packages.nuget_sources", "nuget-source", strings.Join(p.NuGetSources, ","))
			add("deliver.packages.user", "package-user", p.User)
		}
	}
	if n := c.Notify; n != nil {
		add("notify.mention", "mention", n.Mention)
		addBool("notify.always", "always", n.Always)
	}
	return out
}

// early are the fields used before the GitOps repository is read: where it
// is, how to sign in to it, and whether the services file is in it; and
// notify's, which reads the repository's file alone. Its own waas.yaml can't
// set them.
var early = []string{"gitops.repo", "gitops.host", "gitops.ref", "gitops.user", "services.from", "notify."}

// Apply fills each flag of fs that c sets and that isn't given. A flag
// given empty isn't given. A flag the command doesn't have is left out.
// The flags it fills count as given: a layer applied after doesn't change
// them.
func (c *Config) Apply(fs *pflag.FlagSet) error {
	if c == nil {
		return nil
	}
	for _, s := range c.settings() {
		f := fs.Lookup(s.flag)
		if f == nil || given(f) {
			continue
		}
		if err := fs.Set(s.flag, s.value); err != nil {
			return fmt.Errorf("%s: %w", s.field, err)
		}
	}
	return nil
}

// Defaults gives each flag given empty its default back, once every layer
// has had its turn: "--git-ref ”" is main.
func Defaults(fs *pflag.FlagSet) error {
	var err error
	fs.VisitAll(func(f *pflag.Flag) {
		if err == nil && f.Changed && !given(f) && f.DefValue != "" && f.DefValue != "[]" {
			err = fs.Set(f.Name, f.DefValue)
		}
	})
	return err
}

// given says f was given a value: set on the command line, or by a layer,
// and not empty.
func given(f *pflag.Flag) bool {
	if !f.Changed {
		return false
	}
	v := f.Value.String()
	return v != "" && v != "[]"
}

// Find is the waas.yaml in dir: the one of Names there, "" when there is
// none. Two or more is an error.
func Find(dir string) (string, error) {
	var found []string
	for _, n := range Names {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err == nil {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("%s are both there: keep one", strings.Join(found, " and "))
}

// Load reads the waas.yaml at path, strictly: a field it doesn't declare is
// refused.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if problems := strict.Problems(raw, &c); len(problems) > 0 {
		return nil, invalid(path, problems)
	}
	return &c, nil
}

// Local is the repository's waas.yaml: path when it is given, else the one
// in the working directory; nil when there is none.
func Local(path string) (*Config, error) {
	if path == "" {
		found, err := Find(".")
		if err != nil || found == "" {
			return nil, err
		}
		path = found
	}
	return Load(path)
}

// FromGitOps is the GitOps repository's waas.yaml, in its checkout dir; nil
// when there is none. It may not set what is used before it is read.
func FromGitOps(dir string) (*Config, error) {
	path, err := Find(dir)
	if err != nil || path == "" {
		return nil, err
	}
	c, err := Load(path)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, s := range c.settings() {
		for _, e := range early {
			if s.field == e || strings.HasSuffix(e, ".") && strings.HasPrefix(s.field, e) {
				problems = append(problems, s.field+" can't be set here: it is read before this file, or without it; set it in the repository's waas.yaml, or with its flag")
			}
		}
	}
	if len(problems) > 0 {
		return nil, invalid(filepath.Base(path)+" in the GitOps repository", problems)
	}
	return c, nil
}

// invalid is the error of a file with problems, one per line.
func invalid(path string, problems []string) error {
	return errors.New(path + " is not a valid waas.yaml:\n  - " + strings.Join(problems, "\n  - "))
}

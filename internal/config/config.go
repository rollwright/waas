// Package config reads waas.yaml, WaaS's own settings: the repository, where
// the GitOps repository and the services file are, the registry, the plan's
// file, and how deliveries and notices run. The services file says what is
// delivered; this file says how WaaS runs.
//
// Each field stands for a flag of plan, deliver or notify, and fills it when
// the flag isn't given. A flag given wins, then the repository's waas.yaml
// (-f), then the GitOps repository's, then the environment and the flag's
// default.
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
	// Path is where the file was read from.
	Path       string      `yaml:"-" json:"-"`
	Repository *Repository `yaml:"repository" json:"repository,omitempty"`
	GitOps     *GitOps     `yaml:"gitops" json:"gitops,omitempty"`
	Services   *Services   `yaml:"services" json:"services,omitempty"`
	// Registry is where images go, registry/path.
	Registry string   `yaml:"registry" json:"registry,omitempty"`
	Deliver  *Deliver `yaml:"deliver" json:"deliver,omitempty"`
	Notify   *Notify  `yaml:"notify" json:"notify,omitempty"`
	// Plan is the plan's file: plan writes it (--output), deliver reads it
	// (--plan).
	Plan   string  `yaml:"plan" json:"plan,omitempty"`
	GitLab *GitLab `yaml:"gitlab" json:"gitlab,omitempty"`
}

// Repository is the repository delivering.
type Repository struct {
	// Name is its name, looked up in the catalog.
	Name string `yaml:"name" json:"name,omitempty"`
	// Monorepo false: it delivers one service, Service.
	Monorepo *bool  `yaml:"monorepo" json:"monorepo,omitempty"`
	Service  string `yaml:"service" json:"service,omitempty"`
}

// GitLab is the child pipeline plan writes in GitLab CI/CD.
type GitLab struct {
	// Pipeline is the file it is written to.
	Pipeline string `yaml:"pipeline" json:"pipeline,omitempty"`
	// Include are the files it includes, defining .waas-deliver and
	// .waas-notify: URLs, or GitLab include entries as JSON.
	Include []string `yaml:"include" json:"include,omitempty"`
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
// file, for messages. A list sets the flag once per value.
type setting struct {
	field, flag string
	values      []string
}

// settings are the fields c sets.
func (c *Config) settings() []setting {
	var out []setting
	add := func(field, flag, value string) {
		if value != "" {
			out = append(out, setting{field, flag, []string{value}})
		}
	}
	addList := func(field, flag string, values []string) {
		if len(values) > 0 {
			out = append(out, setting{field, flag, values})
		}
	}
	addBool := func(field, flag string, b *bool) {
		if b != nil {
			add(field, flag, strconv.FormatBool(*b))
		}
	}
	if r := c.Repository; r != nil {
		add("repository.name", "repository", r.Name)
		addBool("repository.monorepo", "monorepo", r.Monorepo)
		add("repository.service", "service", r.Service)
	}
	// The plan's file: plan writes it (--output), deliver reads it (--plan).
	add("plan", "output", c.Plan)
	add("plan", "plan", c.Plan)
	if g := c.GitLab; g != nil {
		add("gitlab.pipeline", "gitlab-pipeline", g.Pipeline)
		addList("gitlab.include", "gitlab-include", g.Include)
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
		add("services.file", "services-file", s.File)
		add("services.catalog", "catalog", s.Catalog)
	}
	add("registry", "registry", c.Registry)
	if d := c.Deliver; d != nil {
		addBool("deliver.promote", "promote", d.Promote)
		add("deliver.compare", "compare", d.Compare)
		add("deliver.dashboard_url", "dashboard-url", d.DashboardURL)
		if p := d.Packages; p != nil {
			addBool("deliver.packages.github", "github-packages", p.GitHub)
			addList("deliver.packages.nuget_sources", "nuget-source", p.NuGetSources)
			add("deliver.packages.user", "package-user", p.User)
		}
	}
	if n := c.Notify; n != nil {
		add("notify.mention", "mention", n.Mention)
		addBool("notify.always", "always", n.Always)
	}
	return out
}

// early are the fields used before the GitOps repository is read: the
// repository delivering, the plan's file, where the GitOps repository is,
// how to sign in to it, and whether the services file is in it; and
// notify's, which reads the repository's file alone. Its own waas.yaml can't
// set them.
var early = []string{"repository.", "plan", "gitops.repo", "gitops.host", "gitops.ref", "gitops.user", "services.from", "notify."}

// Apply fills each flag of fs that c sets and that isn't given. A flag
// given empty isn't given. A flag the command doesn't have is left out, and
// so are the repository's fields where the command doesn't take the
// repository: deliver's --service is the planned service's name. The flags it
// fills count as given: a layer applied after doesn't change them.
func (c *Config) Apply(fs *pflag.FlagSet) error {
	if c == nil {
		return nil
	}
	takesRepository := fs.Lookup("repository") != nil
	for _, s := range c.settings() {
		f := fs.Lookup(s.flag)
		if f == nil || given(f) || strings.HasPrefix(s.field, "repository.") && !takesRepository {
			continue
		}
		for _, v := range s.values {
			if err := fs.Set(s.flag, v); err != nil {
				return fmt.Errorf("%s: %w", s.field, err)
			}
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
	c.Path = path
	return &c, nil
}

// Local is the repository's waas.yaml: path when it is given (a file, or a
// directory holding one), else the one in the working directory; nil when
// path isn't given and there is none.
func Local(path string) (*Config, error) {
	dir := path
	if dir == "" {
		dir = "."
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		found, err := Find(dir)
		if err != nil {
			return nil, err
		}
		if found == "" {
			if path != "" {
				return nil, fmt.Errorf("-f %s: no %s there", path, strings.Join(Names, ", "))
			}
			return nil, nil
		}
		path = found
	}
	return Load(path)
}

// ServicesFile is the services file c names in the repository, from c's own
// directory: its directory and file, else its catalog; "" when it names
// neither, or the file is in the GitOps repository.
func (c *Config) ServicesFile() string {
	if c == nil || c.Services == nil || c.Services.From == "gitops" {
		return ""
	}
	s := c.Services
	name := s.File
	if name == "" {
		name = s.Catalog
	}
	if name == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(c.Path), s.Dir, name)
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

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// flags are some of plan's and deliver's flags, as they declare them.
func flags() *pflag.FlagSet {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.String("gitops-repo", "", "")
	fs.String("git-ref", "main", "")
	fs.String("registry", "", "")
	fs.String("services-dir", "", "")
	fs.String("dashboard-url", "", "")
	fs.Bool("promote", true, "")
	fs.StringSlice("nuget-source", nil, "")
	fs.Int("attempts", 3, "")
	return fs
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func value(fs *pflag.FlagSet, name string) string { return fs.Lookup(name).Value.String() }

// A flag given wins; one given empty, or not given, takes the file's; a
// later layer fills only what is left; then a flag given empty takes its
// default back.
func TestApply_Layers(t *testing.T) {
	fs := flags()
	if err := fs.Parse([]string{"--registry", "flag.example/r", "--services-dir", "", "--git-ref", ""}); err != nil {
		t.Fatal(err)
	}
	f := false
	local := &Config{Registry: "local.example/r", Services: &Services{Dir: "services"}, Deliver: &Deliver{Promote: &f}}
	gitops := &Config{Registry: "gitops.example/r", Services: &Services{Dir: "other"},
		Deliver: &Deliver{DashboardURL: "https://cd.example/{app}", Promote: &[]bool{true}[0], Packages: &Packages{NuGetSources: []string{"a", "b"}}},
		GitOps:  &GitOps{Attempts: 5}}
	if err := local.Apply(fs); err != nil {
		t.Fatal(err)
	}
	if err := Defaults(fs); err != nil {
		t.Fatal(err)
	}
	if err := gitops.Apply(fs); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"registry":      "flag.example/r",
		"services-dir":  "services",
		"git-ref":       "main",
		"promote":       "false",
		"dashboard-url": "https://cd.example/{app}",
		"nuget-source":  "[a,b]",
		"attempts":      "5",
	} {
		if got := value(fs, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// A flag the command doesn't have is left out; a nil config sets nothing.
func TestApply_OnlyTheCommandsFlags(t *testing.T) {
	fs := flags()
	c := &Config{Notify: &Notify{Mention: "@here"}, Registry: "r.example/x"}
	if err := c.Apply(fs); err != nil {
		t.Fatal(err)
	}
	if value(fs, "registry") != "r.example/x" {
		t.Error("registry not filled")
	}
	var none *Config
	if err := none.Apply(fs); err != nil {
		t.Error(err)
	}
}

func TestLoad_Strict(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "waas.yaml", "gitops:\n  repo: acme/gitops\n  branch: main\nregistrys: x\n")
	_, err := Load(p)
	for _, want := range []string{`line 3: unknown field "branch"`, `line 4: unknown field "registrys"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
	p = write(t, dir, "ok.yaml", "gitops: { repo: acme/gitops }\nservices: { from: gitops, catalog: services }\ndeliver: { promote: false, packages: { nuget_sources: [a] } }\n")
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.GitOps.Repo != "acme/gitops" || *c.Deliver.Promote || !reflect.DeepEqual(c.Deliver.Packages.NuGetSources, []string{"a"}) {
		t.Errorf("loaded %+v", c)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	if p, err := Find(dir); p != "" || err != nil {
		t.Errorf("none: %q, %v", p, err)
	}
	write(t, dir, "waas.yml", "registry: x\n")
	if p, err := Find(dir); filepath.Base(p) != "waas.yml" || err != nil {
		t.Errorf("one: %q, %v", p, err)
	}
	write(t, dir, "waas.json", `{"registry": "x"}`)
	if _, err := Find(dir); err == nil || !strings.Contains(err.Error(), "keep one") {
		t.Errorf("two: %v", err)
	}
}

// The GitOps repository's file can't set what is used before it is read.
func TestFromGitOps(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "waas.yaml", "gitops: { repo: acme/gitops, attempts: 5 }\nnotify: { mention: '@here' }\nservices: { from: gitops, dir: services }\nregistry: r.example/x\n")
	_, err := FromGitOps(dir)
	for _, want := range []string{"gitops.repo can't be set here", "notify.mention can't be set here", "services.from can't be set here"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
	write(t, dir, "waas.yaml", "gitops: { attempts: 5 }\nservices: { dir: services }\nregistry: r.example/x\n")
	c, err := FromGitOps(dir)
	if err != nil || c.Registry != "r.example/x" {
		t.Errorf("%+v, %v", c, err)
	}
	if c, err := FromGitOps(t.TempDir()); c != nil || err != nil {
		t.Errorf("none: %+v, %v", c, err)
	}
}

// The repository, the plan's file and GitLab's pipeline fill their flags;
// a list sets its flag once per value.
func TestApply_RepositoryPlanGitLab(t *testing.T) {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.String("repository", "", "")
	fs.Bool("monorepo", true, "")
	fs.String("service", "", "")
	fs.String("output", "", "")
	fs.String("gitlab-pipeline", "", "")
	fs.StringArray("gitlab-include", nil, "")
	f := false
	c := &Config{Repository: &Repository{Name: "shop", Monorepo: &f, Service: "api"}, Plan: "plan.json",
		GitLab: &GitLab{Pipeline: "waas-deliveries.yml", Include: []string{"https://a/deliver.yml", `{"project": "acme/ci", "file": "d.yml"}`}}}
	if err := c.Apply(fs); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"repository": "shop", "monorepo": "false", "service": "api", "output": "plan.json", "gitlab-pipeline": "waas-deliveries.yml",
	} {
		if got := value(fs, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got, _ := fs.GetStringArray("gitlab-include"); !reflect.DeepEqual(got, c.GitLab.Include) {
		t.Errorf("gitlab-include = %q", got)
	}

	// deliver doesn't take the repository: its --service is the planned
	// service's, and repository.service leaves it be.
	deliver := pflag.NewFlagSet("deliver", pflag.ContinueOnError)
	deliver.String("service", "", "")
	deliver.String("plan", "", "")
	if err := c.Apply(deliver); err != nil {
		t.Fatal(err)
	}
	if value(deliver, "service") != "" || value(deliver, "plan") != "plan.json" {
		t.Errorf("deliver: service %q, plan %q", value(deliver, "service"), value(deliver, "plan"))
	}
}

// -f names the file, or a directory holding one; without it, the working
// directory's, when there is one.
func TestLocal(t *testing.T) {
	dir := t.TempDir()
	if c, err := Local(dir); c != nil || err == nil || !strings.Contains(err.Error(), "no waas.yaml") {
		t.Errorf("a directory without one: %+v, %v", c, err)
	}
	write(t, dir, "waas.yaml", "registry: r.example/x\nservices: { dir: services, catalog: services }\n")
	for _, path := range []string{dir, filepath.Join(dir, "waas.yaml")} {
		if c, err := Local(path); err != nil || c.Registry != "r.example/x" {
			t.Errorf("%s: %+v, %v", path, c, err)
		}
	}
	t.Chdir(dir)
	c, err := Local("")
	if err != nil || c.ServicesFile() != filepath.Join("services", "services") {
		t.Errorf("the working directory's: %+v, %v", c, err)
	}
	t.Chdir(t.TempDir())
	if c, err := Local(""); c != nil || err != nil {
		t.Errorf("none: %+v, %v", c, err)
	}
}

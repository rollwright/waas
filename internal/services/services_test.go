package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const catalog = `{
  "metadata": {"default_environments": ["staging", "production"]},
  "repositories": {
    "shop": {"project": {"type": "nx", "version": "24.x", "image": "mirror/node"}}
  },
  "services": [
    {"repository": "shop", "name": "web", "project": {"version": "22.x"}},
    {"repository": "shop", "name": "admin", "environments": ["staging"]},
    {"repository": "billing", "name": "billing", "extra": {"replicas": 2}},
    {"name": "loner"}
  ]
}`

// write puts files (name → content) in a temp dir and returns its path.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func names(entries Entries) []string {
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestParse_Problems(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"invalid JSON":            {`{"services": [`, "invalid JSON"},
		"no services key":         {`{}`, `missing the "services" key`},
		"services not a list":     {`{"services": {}}`, `expected a list, got an object`},
		"entry without name":      {`{"services": [{"name": "a"}, {"name": ""}]}`, "services[1] is missing its name"},
		"environments not list":   {`{"services": [{"name": "a", "environments": "staging"}]}`, "expected a list, got text"},
		"repositories not object": {`{"repositories": [], "services": []}`, `expected an object, got a list`},
		"repository defaults":     {`{"repositories": {"shop": 1}, "services": []}`, "expected an object, got a number"},
		"project not text":        {`{"services": [{"name": "a", "project": 1}]}`, "services[0].project must be a project type, or an object"},
		"project field":           {`{"repositories": {"r": {"project": {"type": "nx", "node": "22"}}}, "services": []}`, `unknown field "node"`},
		"project version":         {`{"services": [{"name": "a", "project": {"version": 9}}]}`, "services[0].project.version must be text"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse("s.json", []byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
	// Every problem at once, not only the first: the file's shape first,
	// then, once it is right, what it says.
	_, err := Parse("s.json", []byte(`{"services": [{"name": "a", "image": "x"}, {"name": "b", "environments": 1}]}`))
	if inv, ok := err.(*Invalid); !ok || len(inv.Problems) != 2 {
		t.Errorf("err = %v, want both problems", err)
	}
	_, err = Parse("s.json", []byte(`{"services": [{"name": ""}, {"name": "b", "project": 1}]}`))
	if inv, ok := err.(*Invalid); !ok || len(inv.Problems) != 2 {
		t.Errorf("err = %v, want both problems", err)
	}
}

func TestWithDefaults_MergesObjectsEntryWins(t *testing.T) {
	f, err := Parse("s.json", []byte(catalog))
	if err != nil {
		t.Fatal(err)
	}
	got := f.WithDefaults(f.Services[0])
	want := Entry{
		"repository": "shop", "name": "web",
		"project": map[string]any{"type": "nx", "version": "22.x", "image": "mirror/node"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if got.Project() != (Project{Type: "nx", Version: "22.x", Image: "mirror/node"}) {
		t.Errorf("project: %+v", got.Project())
	}
	if f.Services[0].Project().Type != "" {
		t.Error("the file's entry was changed")
	}
}

func TestResolve(t *testing.T) {
	envs := []string{"staging", "production"}
	dir := write(t, map[string]string{
		"services.json": catalog,
		"mono.json":     `{"services": [{"name": "a"}, {"name": "b", "environments": ["production"]}]}`,
		"poly.json":     `{"services": [{"name": "a"}, {"name": "b"}]}`,
	})
	p := func(name string) string { return filepath.Join(dir, name) }

	for name, tc := range map[string]struct {
		req                      Request
		monorepo                 bool
		service                  string
		all, staging, production []string
	}{
		"by name": {
			req:     Request{ByName: true, Service: "solo"},
			service: "solo",
			all:     []string{"solo"}, staging: []string{"solo"}, production: []string{"solo"},
		},
		"own file, monorepo": {
			req:      Request{File: p("mono.json"), Monorepo: true},
			monorepo: true,
			all:      []string{"a", "b"}, staging: []string{"a"}, production: []string{"a", "b"},
		},
		"own file, polyrepo takes its entry": {
			req:     Request{File: p("poly.json"), Service: "b"},
			service: "b",
			all:     []string{"b"}, staging: []string{"b"}, production: []string{"b"},
		},
		"catalog, several entries are a monorepo": {
			req:      Request{File: p("shop.json"), Catalog: p("services.json"), Repository: "shop", Service: "shop", Monorepo: false},
			monorepo: true,
			all:      []string{"web", "admin"}, staging: []string{"web", "admin"}, production: []string{"web"},
		},
		"catalog, the service input picks one of the repository's": {
			req:     Request{File: p("shop.json"), Catalog: p("services.json"), Repository: "shop", Service: "admin", Monorepo: true},
			service: "admin",
			all:     []string{"admin"}, staging: []string{"admin"}, production: []string{},
		},
		"catalog, one entry is a polyrepo under the entry's name": {
			req:     Request{File: p("billing.json"), Catalog: p("services.json"), Repository: "billing-svc", Service: "billing", Monorepo: true},
			service: "billing",
			all:     []string{"billing"}, staging: []string{"billing"}, production: []string{"billing"},
		},
		"catalog by repository": {
			req:     Request{File: p("x.json"), Catalog: p("services.json"), Repository: "billing", Service: "billing-repo"},
			service: "billing",
			all:     []string{"billing"}, staging: []string{"billing"}, production: []string{"billing"},
		},
		"no file, not in the catalog, polyrepo delivers by name": {
			req:     Request{File: p("x.json"), Catalog: p("services.json"), Repository: "x", Service: "x"},
			service: "x",
			all:     []string{"x"}, staging: []string{"x"}, production: []string{"x"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.req.Environments = envs
			m, err := Resolve(tc.req)
			if err != nil {
				t.Fatal(err)
			}
			if m.Monorepo != tc.monorepo || m.Service != tc.service {
				t.Errorf("monorepo, service = %v, %q; want %v, %q", m.Monorepo, m.Service, tc.monorepo, tc.service)
			}
			for what, pair := range map[string][2][]string{
				"all":        {names(m.All), tc.all},
				"staging":    {names(m.Environments["staging"]), tc.staging},
				"production": {names(m.Environments["production"]), tc.production},
			} {
				if !reflect.DeepEqual(pair[0], pair[1]) {
					t.Errorf("%s = %v, want %v", what, pair[0], pair[1])
				}
			}
		})
	}
}

func TestResolve_Errors(t *testing.T) {
	dir := write(t, map[string]string{
		"services.json": catalog,
		"poly.json":     `{"services": [{"name": "a"}]}`,
		"empty.json":    `{"services": []}`,
	})
	p := func(name string) string { return filepath.Join(dir, name) }
	for name, tc := range map[string]struct {
		req  Request
		want string
	}{
		"monorepo with no file and not in the catalog": {Request{File: p("x.json"), Catalog: p("services.json"), Repository: "x", Monorepo: true}, "not in the catalog"},
		"polyrepo's service not in its file":           {Request{File: p("poly.json"), Service: "b"}, `no service named "b"`},
		"no services":                                  {Request{File: p("empty.json"), Monorepo: true}, "at least one"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Resolve(tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

// extra passes through, numbers as written.
func TestResolve_CarriesExtra(t *testing.T) {
	dir := write(t, map[string]string{"s.json": `{"services": [{"name": "a", "extra": {"replicas": 2, "ratio": 0.10, "k": [1]}}]}`})
	m, err := Resolve(Request{File: filepath.Join(dir, "s.json"), Monorepo: true})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(m.All)
	if want := `[{"extra":{"k":[1],"ratio":0.10,"replicas":2},"name":"a"}]`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// "project" is the type alone, or an object; a service's merges over its
// repository's key by key.
func TestProject(t *testing.T) {
	f, err := Parse("s.json", []byte(`{
	  "repositories": {"shop": {"project": "dotnet"}},
	  "services": [{"repository": "shop", "name": "api", "project": {"version": "8.0.x"}}, {"name": "plain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.WithDefaults(f.Services[0]).Project(); got != (Project{Type: "dotnet", Version: "8.0.x"}) {
		t.Errorf("merged: %+v", got)
	}
	if got := f.WithDefaults(f.Services[1]).Project(); got != (Project{}) {
		t.Errorf("none: %+v", got)
	}
}

func TestRequest_Reach(t *testing.T) {
	r := Request{Repository: "shop", Catalog: "services", Monorepo: true}
	got, err := r.Reach(FromRepository, "gitops", "services", true)
	if err != nil || got.File != "gitops/services/shop" || got.Catalog != "gitops/services/services" {
		t.Errorf("reached: %+v, %v", got, err)
	}
	if got, _ := (Request{File: "/abs/s.yaml"}).Reach(FromRepository, "d", "", true); got.File != "/abs/s.yaml" || got.Catalog != "" {
		t.Errorf("absolute: %+v", got)
	}
	if _, err := r.Reach(FromGitOps, "", "", false); err == nil {
		t.Error("an unreachable monorepo: no error")
	}
	if got, err := (Request{Repository: "api", Service: "api"}).Reach(FromGitOps, "", "", false); err != nil || !got.ByName {
		t.Errorf("an unreachable polyrepo delivers by name: %+v, %v", got, err)
	}
}

func TestRequest_ReachDir(t *testing.T) {
	r := Request{Repository: "shop", Monorepo: true}
	for _, c := range []struct{ from, base, dir, want, root string }{
		{FromRepository, ".", "services", "services/shop", ""},
		{FromRepository, ".", "/abs/services", "/abs/services/shop", ""},
		{FromGitOps, "/clone", "services", "/clone/services/shop", "/clone"},
		{FromGitOps, "/clone", "", "/clone/shop", "/clone"},
	} {
		got, err := r.Reach(c.from, c.base, c.dir, true)
		if err != nil || got.File != c.want || got.Root != c.root {
			t.Errorf("Reach(%q, %q, %q) = %q in %q, %v; want %q in %q", c.from, c.base, c.dir, got.File, got.Root, err, c.want, c.root)
		}
	}
	if _, err := r.Reach(FromGitOps, "/clone", "/abs/services", true); err == nil {
		t.Error("an absolute directory in the GitOps repository: no error")
	}
}

// From the GitOps repository, the plan names its file there, not in the
// clone; so does a file that isn't found.
func TestResolve_NamesFilesInRoot(t *testing.T) {
	root := write(t, map[string]string{"shop.json": `{"services": [{"name": "a"}]}`})
	m, err := Resolve(Request{File: filepath.Join(root, "shop"), Repository: "shop", Monorepo: true, Root: root})
	if err != nil || m.Source != "shop.json" {
		t.Fatalf("source %q, %v; want shop.json", m.Source, err)
	}
	_, err = Resolve(Request{File: filepath.Join(root, "x"), Catalog: filepath.Join(root, "c"), Repository: "x", Monorepo: true, Root: root})
	if err == nil || strings.Contains(err.Error(), root) {
		t.Errorf("not found names the clone: %v", err)
	}
}

package services

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const withEnvironments = `{
  "metadata": {
    "environments": [
      {"name": "uat", "branch": "develop", "domain": "shop-uat", "build_configuration": "Debug"},
      {"name": "staging", "branch": "release", "domain": "shop-stg", "build_configuration": "Release"},
      {"name": "production", "branch": "main", "domain": "shop", "build_configuration": "Release"}
    ]
  },
  "repositories": {
    "legacy": {"project": "dotnet", "branches": {"dev": "staging", "master": "production"}}
  },
  "services": [
    {"repository": "shop", "name": "web"},
    {"repository": "shop", "name": "admin", "environments": ["uat", "staging"]},
    {"repository": "legacy", "name": "old"}
  ]
}`

func TestEnvironments_Parsed(t *testing.T) {
	f, err := Parse("s.json", []byte(withEnvironments))
	if err != nil {
		t.Fatal(err)
	}
	want := Environments{
		{Name: "uat", Branch: "develop", Domain: "shop-uat", BuildConfiguration: "Debug"},
		{Name: "staging", Branch: "release", Domain: "shop-stg", BuildConfiguration: "Release"},
		{Name: "production", Branch: "main", Domain: "shop", BuildConfiguration: "Release"},
	}
	if !reflect.DeepEqual(f.Environments, want) {
		t.Errorf("environments = %+v", f.Environments)
	}
}

func TestEnvironmentsFor_RepositoryBranchesReplaceTheFiles(t *testing.T) {
	f, err := Parse("s.json", []byte(withEnvironments))
	if err != nil {
		t.Fatal(err)
	}
	branches := func(envs Environments) []string {
		var out []string
		for _, e := range envs {
			out = append(out, e.Name+"="+e.Branch)
		}
		return out
	}
	if got, want := branches(f.EnvironmentsFor("shop")), []string{"uat=develop", "staging=release", "production=main"}; !reflect.DeepEqual(got, want) {
		t.Errorf("shop: %v, want %v", got, want)
	}
	// legacy maps dev and master; uat, which it doesn't map, takes no branch.
	if got, want := branches(f.EnvironmentsFor("legacy")), []string{"uat=", "staging=dev", "production=master"}; !reflect.DeepEqual(got, want) {
		t.Errorf("legacy: %v, want %v", got, want)
	}
	// branches is routing, not a field of the repository's services.
	if _, has := f.WithDefaults(f.Services[2])["branches"]; has {
		t.Error("branches merged into a service")
	}
}

func TestEnvironments_Problems(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"not a list":       {`{"metadata": {"environments": {}}, "services": []}`, "metadata.environments must be a list"},
		"no name":          {`{"metadata": {"environments": [{"branch": "dev"}]}, "services": []}`, "[0] is missing its name"},
		"name twice":       {`{"metadata": {"environments": [{"name": "a"}, {"name": "a"}]}, "services": []}`, "a is listed twice"},
		"branch twice":     {`{"metadata": {"environments": [{"name": "a", "branch": "dev"}, {"name": "b", "branch": "dev"}]}, "services": []}`, "branch dev delivers to both a and b"},
		"field not text":   {`{"metadata": {"environments": [{"name": "a", "domain": 1}]}, "services": []}`, "[0].domain must be text"},
		"unknown env":      {`{"metadata": {"environments": [{"name": "a"}]}, "repositories": {"r": {"branches": {"dev": "b"}}}, "services": []}`, "b is not an environment"},
		"two branches":     {`{"metadata": {"environments": [{"name": "a"}]}, "repositories": {"r": {"branches": {"dev": "a", "x": "a"}}}, "services": []}`, "both deliver to a"},
		"no environments":  {`{"repositories": {"r": {"branches": {"dev": "a"}}}, "services": []}`, "needs metadata.environments"},
		"branches not map": {`{"metadata": {"environments": [{"name": "a"}]}, "repositories": {"r": {"branches": ["dev"]}}, "services": []}`, "must be an object of branch"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse("s.json", []byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestRouteBranch(t *testing.T) {
	f, err := Parse("s.json", []byte(withEnvironments))
	if err != nil {
		t.Fatal(err)
	}
	envs := f.EnvironmentsFor("shop")

	r, err := RouteBranch(envs, "main")
	if err != nil || !r.Deliver || r.Name != "production" || r.Domain != "shop" {
		t.Fatalf("main: %+v, %v", r, err)
	}
	if r.PromoteFrom == nil || r.PromoteFrom.Name != "staging" || r.PromoteFrom.Domain != "shop-stg" {
		t.Errorf("main promotes from %+v, want staging", r.PromoteFrom)
	}
	if r, _ := RouteBranch(envs, "develop"); r.PromoteFrom != nil {
		t.Errorf("the first environment promotes from nothing, got %+v", r.PromoteFrom)
	}
	if r, err := RouteBranch(envs, "feature/x"); err != nil || r.Deliver {
		t.Errorf("an unmapped branch: %+v, %v; want no delivery and no error", r, err)
	}
	if _, err := RouteBranch(envs, ""); err == nil {
		t.Error("an empty branch routed")
	}
}

func TestResolve_EnvironmentsFromTheFile(t *testing.T) {
	dir := write(t, map[string]string{"services.json": withEnvironments})
	m, err := Resolve(Request{File: filepath.Join(dir, "shop.json"), Catalog: filepath.Join(dir, "services.json"), Repository: "shop", Service: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for env, list := range m.Environments {
		got[env] = names(list)
	}
	// web has no environments of its own: it delivers to every environment the
	// file declares. admin lists uat and staging.
	want := map[string][]string{"uat": {"web", "admin"}, "staging": {"web", "admin"}, "production": {"web"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("services per environment = %v, want %v", got, want)
	}
	if len(m.Routes) != 3 || m.Routes[0].Branch != "develop" {
		t.Errorf("routes = %+v", m.Routes)
	}
}

func TestPlanPush(t *testing.T) {
	dir := write(t, map[string]string{"services.json": withEnvironments, "plain.json": `{"services": [{"name": "a"}]}`})
	cat := filepath.Join(dir, "services.json")

	p, err := PlanPush(Request{File: filepath.Join(dir, "none.json"), Catalog: cat, Repository: "shop", Service: "shop"}, "main")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Deliver || p.Name != "production" || p.Domain != "shop" || p.PromoteFrom.Name != "staging" || !p.Monorepo {
		t.Errorf("plan = %+v", p)
	}
	if got := names(p.Services); !reflect.DeepEqual(got, []string{"web"}) {
		t.Errorf("services = %v, want [web]", got)
	}

	// legacy's own branches.
	p, _ = PlanPush(Request{File: filepath.Join(dir, "none.json"), Catalog: cat, Repository: "legacy", Service: "legacy"}, "master")
	if !p.Deliver || p.Name != "production" || p.Service != "old" {
		t.Errorf("legacy on master = %+v", p)
	}

	// A branch no environment takes.
	p, _ = PlanPush(Request{File: filepath.Join(dir, "none.json"), Catalog: cat, Repository: "shop", Service: "shop"}, "feature/x")
	if p.Deliver || len(p.Services) != 0 {
		t.Errorf("feature/x = %+v", p)
	}

	// A file without environments takes the defaults.
	p, _ = PlanPush(Request{File: filepath.Join(dir, "plain.json"), Monorepo: true}, "dev")
	if !p.Deliver || p.Name != "staging" || p.Domain != "staging" || p.BuildConfiguration != "Release" || len(p.Services) != 1 {
		t.Errorf("defaults on dev = %+v", p)
	}

	// No file at all: the polyrepo by its name, with the defaults.
	p, _ = PlanPush(Request{ByName: true, Service: "api"}, "main")
	if !p.Deliver || p.Name != "production" || names(p.Services)[0] != "api" {
		t.Errorf("by name on main = %+v", p)
	}
}

// A file without environments gets the default routes, in Resolve as in a
// plan, and as a copy: changing them changes nothing for the next caller.
func TestResolve_DefaultRoutesAreACopy(t *testing.T) {
	dir := write(t, map[string]string{"s.json": `{"services": [{"name": "a"}]}`})
	m, err := Resolve(Request{File: filepath.Join(dir, "s.json"), Monorepo: true})
	if err != nil {
		t.Fatal(err)
	}
	resolved := deliverOn(defaultRoutes(), defaultDeliverOn())
	if !reflect.DeepEqual(m.Routes, resolved) {
		t.Errorf("routes = %+v, want the defaults", m.Routes)
	}
	m.Routes[0].Branch = "changed"
	if DefaultRoutes[0].Branch != "dev" {
		t.Fatalf("changing a matrix's routes changed DefaultRoutes: %+v", DefaultRoutes)
	}
	if by := byName(Request{Service: "x"}); !reflect.DeepEqual(by.Routes, resolved) {
		t.Errorf("by name: routes = %+v", by.Routes)
	}
}

func TestDeliverOn(t *testing.T) {
	merged, push := DeliverOn{Merged: true}, DeliverOn{}
	tagged := DeliverOn{Merged: true, Message: &MessageRule{Contains: "[deliver]"}}
	dir := write(t, map[string]string{
		"merged.json": `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "deliver_on": "push"}, {"name": "production", "branch": "main"}]},
		  "services": [{"name": "a"}]}`,
		"push.json": `{"metadata": {"deliver_on": "push", "environments": [{"name": "staging", "branch": "dev"}, {"name": "production", "branch": "main", "deliver_on": "merged"}]},
		  "services": [{"name": "a"}]}`,
		"object.json": `{"metadata": {"deliver_on": {"merged": true, "message": {"contains": "[deliver]"}}, "environments": [{"name": "staging", "branch": "dev", "deliver_on": {}}, {"name": "production", "branch": "main"}]},
		  "services": [{"name": "a"}]}`,
		"none.json": `{"services": [{"name": "a"}]}`,
		"meta.json": `{"metadata": {"deliver_on": "push"}, "services": [{"name": "a"}]}`,
	})
	for file, want := range map[string][2]DeliverOn{
		// The environment's own wins, else metadata.deliver_on, else merged.
		"merged.json": {push, merged},
		"push.json":   {push, merged},
		// The object form; {} is push.
		"object.json": {push, tagged},
		// No environments declared: the default routes take merged...
		"none.json": {merged, merged},
		// ...or metadata.deliver_on.
		"meta.json": {push, push},
	} {
		m, err := Resolve(Request{File: filepath.Join(dir, file), Repository: "r", Service: "a"})
		if err != nil {
			t.Fatal(err)
		}
		got := [2]DeliverOn{*m.Routes[0].DeliverOn, *m.Routes[1].DeliverOn}
		if got[0].String() != want[0].String() || got[1].String() != want[1].String() {
			t.Errorf("%s: deliver_on = %v, want %v", file, got, want)
		}
	}
	for doc, want := range map[string]string{
		`{"metadata": {"deliver_on": "always"}, "services": []}`:                              `metadata.deliver_on is "always": it must be merged, push or an object`,
		`{"metadata": {"deliver_on": 1}, "services": []}`:                                     `metadata.deliver_on must be merged, push or an object`,
		`{"metadata": {"environments": [{"name": "a", "deliver_on": true}]}, "services": []}`: "metadata.environments[0].deliver_on must be",
		`{"metadata": {"deliver_on": {"tag": "x"}}, "services": []}`:                          "metadata.deliver_on.tag is not a condition",
		`{"metadata": {"deliver_on": {"message": {}}}, "services": []}`:                       "metadata.deliver_on.message needs contains, starts_with or matches",
		`{"metadata": {"deliver_on": {"message": {"matches": "("}}}, "services": []}`:         "metadata.deliver_on.message.matches: error parsing regexp",
		`{"metadata": {"deliver_on": {"message": {"has": "x"}}}, "services": []}`:             "metadata.deliver_on.message.has is not a message condition",
	} {
		if _, err := Parse("s.json", []byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to mention %q", doc, err, want)
		}
	}
}

func TestDeliverOn_String(t *testing.T) {
	for want, d := range map[string]DeliverOn{
		"push":                                 {},
		"merged":                               {Merged: true},
		`merged, message contains "[deliver]"`: {Merged: true, Message: &MessageRule{Contains: "[deliver]"}},
		`message starts with "release:", message matches "v\d+"`: {Message: &MessageRule{StartsWith: "release:", Matches: `v\d+`}},
	} {
		if got := d.String(); got != want {
			t.Errorf("String() = %s, want %s", got, want)
		}
	}
}

func TestAdmit(t *testing.T) {
	plan := func(on *DeliverOn) *Plan {
		return &Plan{Route: Route{Deliver: true, Environment: Environment{Name: "production", DeliverOn: on}}, Services: Entries{{"name": "a"}}}
	}
	asked := 0
	commit := func(message string, merged bool) Commit {
		return Commit{Message: message, Merged: func() (bool, error) { asked++; return merged, nil }}
	}
	tagged := &DeliverOn{Merged: true, Message: &MessageRule{Contains: "[deliver]", StartsWith: "feat", Matches: `#\d+`}}
	for name, tc := range map[string]struct {
		on      *DeliverOn
		commit  Commit
		deliver bool
		asked   int
		trigger string
	}{
		"push":                     {&DeliverOn{}, commit("x", false), true, 0, "production delivers on every push"},
		"unset is merged":          {nil, commit("x", true), true, 1, "production delivers on merged: this push is one"},
		"merged":                   {&DeliverOn{Merged: true}, commit("x", true), true, 1, "production delivers on merged: this push is one"},
		"a direct push":            {&DeliverOn{Merged: true}, commit("x", false), false, 1, "not a merged pull or merge request: production delivers on merged"},
		"every condition":          {tagged, commit("feat: x [deliver] #4", true), true, 1, `production delivers on merged, message contains "[deliver]", message starts with "feat", message matches "#\d+": this push is one`},
		"message first, no asking": {tagged, commit("feat: x #4", true), false, 0, `its message doesn't contain "[deliver]": production delivers on merged, message contains "[deliver]", message starts with "feat", message matches "#\d+"`},
		"starts with":              {tagged, commit("fix: [deliver] #4", true), false, 0, `its message doesn't start with "feat"`},
		"matches":                  {tagged, commit("feat: [deliver]", true), false, 0, `its message doesn't match "#\d+"`},
	} {
		asked = 0
		p := plan(tc.on)
		if err := p.Admit(tc.commit); err != nil {
			t.Fatal(err)
		}
		if p.Deliver != tc.deliver || asked != tc.asked || !strings.HasPrefix(p.Trigger, tc.trigger) || (!tc.deliver && len(p.Services) != 0) {
			t.Errorf("%s: deliver %t, asked %d, trigger %q", name, p.Deliver, asked, p.Trigger)
		}
	}
	p := plan(nil)
	if err := p.Admit(Commit{Merged: func() (bool, error) { return false, errors.New("403") }}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("the forge failing: %v", err)
	}
	asked, p = 0, &Plan{}
	if err := p.Admit(commit("x", true)); err != nil || p.Deliver || asked != 0 {
		t.Errorf("a branch delivering nowhere is left as it is: %+v, asked %d", p.Route, asked)
	}
}

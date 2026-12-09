package deliver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/services"
)

// Preview decides as Run does, and does nothing.
func TestPreview(t *testing.T) {
	ctx := context.Background()
	promoting := func(r *Request) {
		r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
		r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
	}
	for name, tc := range map[string]struct {
		set                func(*Request, *fakes)
		action, next, want string // want: in the reason
	}{
		"build":            {nil, services.Build, tag, ""},
		"unchanged":        {func(r *Request, _ *fakes) { r.Tag = "build-1-sha-aaaaaaa" }, services.Unchanged, "build-1-sha-aaaaaaa", ""},
		"promote":          {func(r *Request, _ *fakes) { promoting(r) }, services.Promote, "build-5-sha-bbbbbbb", ""},
		"code differs":     {func(r *Request, f *fakes) { promoting(r); f.changed = 2 }, services.Build, tag, "building"},
		"promoted already": {func(r *Request, _ *fakes) { promoting(r); r.Tag = "build-1-sha-aaaaaaa" }, services.Unchanged, "build-1-sha-aaaaaaa", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r, d, f := setup(t, "build-5-sha-bbbbbbb")
			if name == "promoted already" {
				// production runs staging's image already
				r, d, f = setup(t, "build-1-sha-aaaaaaa")
			}
			if tc.set != nil {
				tc.set(&r, f)
			}
			c, err := Preview(ctx, r, d)
			if err != nil {
				t.Fatal(err)
			}
			if c.Action != tc.action || c.Next != tc.next || c.Current != "build-1-sha-aaaaaaa" || !strings.Contains(c.Reason, tc.want) {
				t.Errorf("got %+v", c)
			}
			if len(f.log) != 0 || len(f.checked) != 0 {
				t.Errorf("a preview did %v, checked %v", f.log, f.checked)
			}
		})
	}
}

// planFixture is a plan for a push to main: production, promoting from
// staging, api and web; the checkout of setup, where production's web runs
// this run's image already.
func planFixture(t *testing.T) (*services.Plan, Online, *fakes) {
	t.Helper()
	_, d, f := setup(t, "build-5-sha-bbbbbbb")
	prod := filepath.Join(d.GitOpsDir, "environment", "production", "backend.yaml")
	if err := os.WriteFile(prod, []byte("services:\n  api-production:\n    tag: build-1-sha-aaaaaaa\n  web-production:\n    tag: "+tag+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "services.json")
	doc := `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "domain": "staging"}, {"name": "production", "branch": "main", "domain": "production"}]},
	  "services": [{"name": "api"}, {"name": "web"}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := services.PlanPush(services.Request{File: file, Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	return p, Online{Registry: reg, Tag: tag, Commit: commit, Deps: d}, f
}

func TestPlanOnline(t *testing.T) {
	p, o, f := planFixture(t)
	if err := PlanOnline(context.Background(), p, o); err != nil {
		t.Fatal(err)
	}
	api, web := p.Services[0], p.Services[1]
	if api["action"] != services.Promote || api["current"] != "build-1-sha-aaaaaaa" || api["next"] != "build-5-sha-bbbbbbb" || api["preflight"] != true {
		t.Errorf("api: %v", api)
	}
	if web["action"] != services.Unchanged || web["preflight"] != nil {
		t.Errorf("web: %v", web)
	}
	if work := p.Work(); len(work) != 1 || work[0].Name() != "api" || !p.Online {
		t.Errorf("work: %v", work)
	}
	if strings.Join(f.checked, ",") != reg+"/api-production" {
		t.Errorf("checked %v: only what changes, by its delivery name", f.checked)
	}
	if len(f.log) != 0 {
		t.Errorf("a plan did %v", f.log)
	}
}

// Every check runs, each failure is listed, and nothing is marked checked.
func TestPlanOnline_Preflight(t *testing.T) {
	p, o, f := planFixture(t)
	f.changed = 2 // api builds
	f.checkPush = errors.New("denied")
	f.canPush = errors.New("read-only token")
	err := PlanOnline(context.Background(), p, o)
	if err == nil || !strings.Contains(err.Error(), "api: denied") || !strings.Contains(err.Error(), "the GitOps repository: read-only token") {
		t.Fatalf("err: %v", err)
	}
	if p.Services[0]["action"] != services.Build || p.Services[0]["preflight"] != nil {
		t.Errorf("api: %v", p.Services[0])
	}
}

// Nothing changes: the GitOps repository isn't checked.
func TestPlanOnline_NoChanges(t *testing.T) {
	p, o, f := planFixture(t)
	f.canPush = errors.New("never asked")
	o.Tag = "build-1-sha-aaaaaaa"
	f.changed = 2
	prod := filepath.Join(o.Deps.GitOpsDir, "environment", "production", "backend.yaml")
	if err := os.WriteFile(prod, []byte("services:\n  api-production:\n    tag: build-1-sha-aaaaaaa\n  web-production:\n    tag: build-1-sha-aaaaaaa\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := PlanOnline(context.Background(), p, o); err != nil {
		t.Fatal(err)
	}
	if len(p.Work()) != 0 || len(f.checked) != 0 {
		t.Errorf("work %v, checked %v", p.Work(), f.checked)
	}
}

func TestTag(t *testing.T) {
	if got, err := Tag("24", "73c2c4818fb1940194d3832d84d5a38053b52f34"); err != nil || got != "build-24-sha-73c2c48" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Tag("", "73c2c48"); err == nil {
		t.Error("no run")
	}
}

// A delivery the plan checked skips the preflight.
func TestRun_Preflighted(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	f.checkPush = errors.New("would fail")
	r.Preflighted = true
	if _, err := Run(context.Background(), r, d); err != nil {
		t.Fatal(err)
	}
	if len(f.checked) != 0 {
		t.Errorf("checked %v", f.checked)
	}
	r, d, f = setup(t, "build-5-sha-bbbbbbb")
	f.checkPush = errors.New("would fail")
	if _, err := Run(context.Background(), r, d); err == nil || !strings.Contains(err.Error(), "preflight") {
		t.Errorf("unchecked: %v", err)
	}
}

// TestRun_Planned: a delivery from a plan does what it planned; when the
// values changed since, the plan is stale and nothing is done.
func TestRun_Planned(t *testing.T) {
	ctx := context.Background()
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Planned = &services.Change{Action: services.Build, Current: "build-1-sha-aaaaaaa", Next: tag}
	res, err := Run(ctx, r, d)
	if err != nil || res.Outcome != Built {
		t.Fatalf("as planned: %+v %v", res, err)
	}

	r, d, f = setup(t, "build-5-sha-bbbbbbb")
	r.Planned = &services.Change{Action: services.Build, Current: "build-0-sha-0000000", Next: tag}
	_, err = Run(ctx, r, d)
	if err == nil || !strings.Contains(err.Error(), "the plan is stale for api-production: it planned build: build-0-sha-0000000 → "+tag+
		", and now it would build: build-1-sha-aaaaaaa → "+tag+": plan again") {
		t.Errorf("stale: %v", err)
	}
	if len(f.log) != 0 || len(f.checked) != 0 {
		t.Errorf("a stale plan did %v, checked %v", f.log, f.checked)
	}

	// The plan said promote; the environment before has a new image since.
	r, d, _ = setup(t, "build-6-sha-cccccc0")
	r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
	r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
	r.Planned = &services.Change{Action: services.Promote, Current: "build-1-sha-aaaaaaa", Next: "build-5-sha-bbbbbbb"}
	if _, err := Run(ctx, r, d); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Errorf("stale promotion: %v", err)
	}
}

func TestChangeString(t *testing.T) {
	for c, want := range map[services.Change]string{
		{Action: services.Build, Next: "b"}:                   "build: nothing → b",
		{Action: services.Promote, Current: "a", Next: "b"}:   "promote: a → b",
		{Action: services.Unchanged, Current: "a", Next: "a"}: "unchanged: a",
	} {
		if got := c.String(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

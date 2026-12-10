package services

import (
	"encoding/json"
	"testing"
)

func TestEntryAccessors(t *testing.T) {
	e := Entry{"name": "api", "repository": "shop", "service_type": "web", "promote": false, "count": 3}
	if e.Name() != "api" || e.Repository() != "shop" || e.Text("service_type") != "web" || e.Text("count") != "" || e.Text("none") != "" {
		t.Errorf("text: %v", e)
	}
	if e.Promotes() || !(Entry{}).Promotes() {
		t.Error("promote: only an explicit false stops it")
	}
	if (Entry{}).Change() != (Change{}) || (Entry{}).Preflighted() {
		t.Error("an offline entry has no change")
	}
	c := Change{Action: Promote, Current: "build-1", Next: "build-2", Reason: "same code"}
	e.SetChange(c)
	e.SetPreflighted()
	if e.Change() != c || !e.Preflighted() {
		t.Errorf("set: %v", e)
	}
}

// A planned entry's targets read back the same from a plan file.
func TestEntryTargets(t *testing.T) {
	want := Target{Path: "environment/staging", Key: `."services"."api-s"`, Tag: `."services"."api-s"."tag"`}
	e := Entry{"gitops": want}
	if got, err := e.GitOps(); err != nil || got != want {
		t.Errorf("in process: %v, %v", got, err)
	}
	raw, _ := json.Marshal(e)
	var read Entry
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if got, err := read.GitOps(); err != nil || got != want {
		t.Errorf("from JSON: %v, %v", got, err)
	}
	if _, err := read.GitOpsFrom(); err == nil {
		t.Error("no gitops_from: an error")
	}
}

func TestPlanWorkAndTotals(t *testing.T) {
	p := &Plan{Services: Entries{{"name": "a"}, {"name": "b"}}}
	if len(p.Work()) != 2 {
		t.Error("offline: every service is work")
	}
	p.Services[0].SetChange(Change{Action: Build})
	p.Services[1].SetChange(Change{Action: Unchanged})
	if w := p.Work(); len(w) != 1 || w[0].Name() != "a" {
		t.Errorf("work %v", w)
	}
	want := []Total{{Build, 1}, {Promote, 0}, {Unchanged, 1}}
	got := p.Totals()
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("totals %v", got)
		}
	}
	if Key("api", "s") != "api-s" || Key("api", "") != "api" {
		t.Error("key")
	}
}

func TestDeliveryNameWithoutDomain(t *testing.T) {
	f := &File{Services: []Entry{{"name": "api"}}}
	env := Environment{Name: "dev"}
	to, err := f.TargetFor(env, f.Services[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := `."services"."api"`; to.Key != want {
		t.Errorf("key without a domain = %s, want %s", to.Key, want)
	}
	to, err = f.TargetFor(Environment{Name: "live", Domain: "l"}, f.Services[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := `."services"."api-l"`; to.Key != want {
		t.Errorf("key with a domain = %s, want %s", to.Key, want)
	}
}

func TestPlanUnchanged(t *testing.T) {
	one := &Plan{Route: Route{Environment: Environment{Name: "staging"}}, Services: Entries{{"name": "airlinegds"}}}
	if got := one.Unchanged(); got != "airlinegds in staging runs this image already" {
		t.Errorf("one service: %q", got)
	}
	many := &Plan{Route: Route{Environment: Environment{Name: "staging"}}, Services: Entries{{"name": "a"}, {"name": "b"}}}
	if got := many.Unchanged(); got != "staging runs every image already" {
		t.Errorf("several: %q", got)
	}
}

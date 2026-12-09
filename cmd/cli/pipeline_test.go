package cli

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/rollwright/waas/internal/services"
)

func TestGitLabPipeline(t *testing.T) {
	p, err := services.PlanPush(services.Request{File: "../../examples/minimal/services/services.yaml", Repository: "shop", Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	out, err := gitlabPipeline(*p, []string{"https://example.com/deliver.yml", `{"project": "acme/ci", "file": "waas.yml"}`})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	inc := got["include"].([]any)
	if inc[0].(map[string]any)["remote"] != "https://example.com/deliver.yml" || inc[1].(map[string]any)["project"] != "acme/ci" {
		t.Errorf("include %v", inc)
	}
	api := got["deliver api"].(map[string]any)
	if api["extends"] != ".waas-deliver" || api["variables"].(map[string]any)["WAAS_ENTRY"] != "api" {
		t.Errorf("deliver api %v", api)
	}
	if _, ok := got["deliver storefront"]; !ok {
		t.Errorf("no storefront job:\n%s", out)
	}
	notify := got["notify"].(map[string]any)
	if len(notify["needs"].([]any)) != 2 || notify["variables"].(map[string]any)["WAAS_EXPECT"] != "storefront-shop,api-shop" {
		t.Errorf("notify %v", notify)
	}

	none, err := gitlabPipeline(services.Plan{Route: services.Route{}}, nil)
	if err != nil || yaml.Unmarshal([]byte(none), &got) != nil {
		t.Fatalf("%v\n%s", err, none)
	}
	if _, err := gitlabPipeline(*p, nil); err == nil {
		t.Error("no include: no error")
	}
}

// An online plan's unchanged services get no job; with nothing changing,
// the pipeline says so.
func TestGitLabPipeline_Changes(t *testing.T) {
	p, err := services.PlanPush(services.Request{File: "../../examples/minimal/services/services.yaml", Repository: "shop", Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	p.Online = true
	p.Services[0].SetChange(services.Change{Action: services.Build})
	p.Services[1].SetChange(services.Change{Action: services.Unchanged})
	out, err := gitlabPipeline(*p, []string{"https://example.com/deliver.yml"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["deliver "+p.Services[0].Name()]; !ok {
		t.Errorf("no job for the change:\n%s", out)
	}
	if _, ok := got["deliver "+p.Services[1].Name()]; ok {
		t.Errorf("a job for the unchanged:\n%s", out)
	}
	p.Services[0].SetChange(services.Change{Action: services.Unchanged})
	out, _ = gitlabPipeline(*p, nil)
	if !strings.Contains(out, "no changes: production runs every image already") {
		t.Errorf("no changes:\n%s", out)
	}
}

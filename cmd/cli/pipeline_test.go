package cli

import (
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/rollwright/waas/internal/services"
)

func TestGitLabPipeline(t *testing.T) {
	p, err := services.PlanPush(services.Request{File: "../../examples/minimal/services/services.yaml", Repository: "shop", Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	out, err := gitlabPipeline(*p, []string{"https://example.com/deploy.yml", `{"project": "acme/ci", "file": "waas.yml"}`})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	inc := got["include"].([]any)
	if inc[0].(map[string]any)["remote"] != "https://example.com/deploy.yml" || inc[1].(map[string]any)["project"] != "acme/ci" {
		t.Errorf("include %v", inc)
	}
	api := got["deploy api"].(map[string]any)
	if api["extends"] != ".waas-deploy" || api["variables"].(map[string]any)["WAAS_ENTRY"] != "api" {
		t.Errorf("deploy api %v", api)
	}
	if _, ok := got["deploy storefront"]; !ok {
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

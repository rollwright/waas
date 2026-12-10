package deliver

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/notify"
)

const plan = `{
  "deliver": true, "name": "production", "branch": "main", "domain": "shop", "build_configuration": "Release", "tag": "build-9-sha-0bf6e22",
  "promote_from": {"name": "staging", "branch": "dev", "domain": "shop-staging"},
  "services": [
    {"name": "web", "project": {"type": "nx", "version": "20.x", "image": "mirror/node:20"}, "service_type": "frontend", "dockerfile": "web.Dockerfile", "docker_target": "serve",
     "delivery_name": "web-shop", "delivery_name_from": "web-shop-staging",
     "action": "build", "current": "build-8-sha-1111111", "next": "build-9-sha-0bf6e22",
     "gitops": {"path": "environment/production", "key": ".services.web-shop"},
     "gitops_from": {"path": "environment/staging"}},
    {"name": "api", "project": {"type": "dotnet"}, "directory": "src/Api", "promote": false,
     "delivery_name": "api-shop", "delivery_name_from": "api-shop-staging",
     "tests": [{"name": "unit", "phase": "pre_build", "run": "make test"}]}
  ],
  "signing": {"keyless": {"enabled": true, "identity": "^https://github.com/acme/", "issuer": "https://issuer"}},
  "config": {"deliver": {"dashboard_url": "https://cd.example/{app}"}, "gitops": {"attempts": 5}}
}`

func TestFromPlan(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(file, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := Command(func() ci.Context { return &ci.Plain{} })
	fs := cmd.Flags()
	if err := fs.Set("directory", "given"); err != nil {
		t.Fatal(err)
	}
	if err := fromPlan(fs, file, "web"); err != nil {
		t.Fatal(err)
	}
	for flag, want := range map[string]string{
		"deliver-as": "web-shop", "environment": "production", "configuration": "Release", "type": "nx",
		"project-version": "20.x", "project-image": "mirror/node:20", "dockerfile": "web.Dockerfile", "docker-target": "serve",
		"service-type": "frontend", "nx-project": "web", "directory": "given",
		"gitops":               `{"key":".services.web-shop","path":"environment/production"}`,
		"promote-from-service": "web-shop-staging", "promote-from-environment": "staging",
		"promote-from-gitops": `{"path":"environment/staging"}`, "signing-keyless": "true",
		"signing-identity": "^https://github.com/acme/", "signing-issuer": "https://issuer", "tests": "",
		// An online plan's decision, and the tag it decided with.
		"planned": `{"action":"build","current":"build-8-sha-1111111","next":"build-9-sha-0bf6e22"}`, "tag": "build-9-sha-0bf6e22",
		// The GitOps repository's waas.yaml, as the plan read it.
		"dashboard-url": "https://cd.example/{app}", "attempts": "5",
	} {
		if got := fs.Lookup(flag).Value.String(); got != want {
			t.Errorf("--%s = %q, want %q", flag, got, want)
		}
	}

	cmd = Command(func() ci.Context { return &ci.Plain{} })
	if err := fromPlan(cmd.Flags(), file, "api"); err != nil {
		t.Fatal(err)
	}
	if got := cmd.Flags().Lookup("tests").Value.String(); got != `[{"name":"unit","phase":"pre_build","run":"make test"}]` {
		t.Errorf("tests %s", got)
	}
	if got := cmd.Flags().Lookup("nx-project").Value.String(); got != "" {
		t.Errorf("dotnet got an nx project: %s", got)
	}
	if got := cmd.Flags().Lookup("promote-from-service").Value.String(); got != "" {
		t.Errorf(`"promote": false still promotes from %s`, got)
	}
	if got := cmd.Flags().Lookup("planned").Value.String(); got != "" {
		t.Errorf("an entry the plan didn't decide is planned: %s", got)
	}
	if err := fromPlan(cmd.Flags(), file, "nope"); err == nil {
		t.Error("an unknown entry: no error")
	}
	if _, _, err := deliver(t, "--plan", file); err == nil {
		t.Error("--plan without --service: no error")
	}
}

// TestDeliver_FromPlan delivers a plan's entry: its values key and environment
// come from the plan, and the re-run stops unchanged.
func TestDeliver_FromPlan(t *testing.T) {
	origin := gitopsOrigin(t, "build-12-sha-0bf6e22")
	file := filepath.Join(t.TempDir(), "plan.json")
	p := `{"deliver": true, "name": "staging", "branch": "dev", "domain": "staging", "services": [{"name": "api", "delivery_name": "api-staging", "project": {"type": "generic"}}]}`
	if err := os.WriteFile(file, []byte(p), 0o644); err != nil {
		t.Fatal(err)
	}
	gh := ci.GitHub{Getenv: func(k string) string {
		return map[string]string{"GITHUB_RUN_NUMBER": "12", "GITHUB_SHA": "0bf6e22aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}[k]
	}}
	cmd := Command(func() ci.Context { return gh })
	result := filepath.Join(t.TempDir(), "r.json")
	cmd.SetArgs([]string{"--plan", file, "--service", "api", "--registry", "reg.example/p", "--gitops-repo", origin, "--result", result})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	r, err := notify.ReadOne(result)
	if err != nil || r.Service != "api-staging" || r.Environment != "staging" || r.Outcome != "unchanged" {
		t.Fatalf("%+v %v", r, err)
	}
}

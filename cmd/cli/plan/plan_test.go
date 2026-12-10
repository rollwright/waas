package plan

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ggcr "github.com/google/go-containerregistry/pkg/registry"

	"github.com/rollwright/waas/internal/command"
)

// An online plan reads the GitOps checkout and checks the pushes: only what
// changes delivers, each entry marked checked; the summary shows the
// changes as terraform plan does.
func TestPlan_Online(t *testing.T) {
	t.Setenv("WAAS_MERGED", "true")
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("ARTIFACT_REGISTRY", "")
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "clone")
	values := filepath.Join(clone, "environment", "staging", "backend.yaml")
	for _, step := range []func() error{
		func() error {
			return command.Exec(ctx, command.Args("git", "init", "-q", "--bare", "-b", "main", origin))
		},
		func() error { return command.Exec(ctx, command.Args("git", "clone", "-q", origin, clone)) },
		func() error { return os.MkdirAll(filepath.Dir(values), 0o755) },
		func() error {
			return os.WriteFile(values, []byte("services:\n  a-s:\n    tag: build-1-sha-aaaaaaa\n  b-s:\n    tag: build-2-sha-bbbbbbb\n"), 0o644)
		},
		func() error { return command.Exec(ctx, command.Args("git", "-C", clone, "add", ".")) },
		func() error {
			return command.Exec(ctx, command.Args("git", "-C", clone, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "seed"))
		},
		func() error {
			return command.Exec(ctx, command.Args("git", "-C", clone, "push", "-q", "origin", "HEAD:main"))
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "s.json")
	doc := `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "domain": "s"}]}, "services": [{"name": "a"}, {"name": "b"}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := func(tag string) (map[string]string, string) {
		return inGitHub(t, "plan", "--services-file", file, "--branch", "dev", "--registry", host+"/shop", "--gitops-dir", clone,
			"--tag", tag, "--insecure")
	}

	got, summary := plan("build-2-sha-bbbbbbb")
	if got["deliver"] != "true" || got["changes"] != "1" {
		t.Errorf("outputs: %v", got)
	}
	var matrix []map[string]any
	if err := json.Unmarshal([]byte(got["matrix"]), &matrix); err != nil || len(matrix) != 1 {
		t.Fatalf("matrix %s: %v", got["matrix"], err)
	}
	if a := matrix[0]; a["name"] != "a" || a["action"] != "build" || a["preflight"] != true || a["next"] != "build-2-sha-bbbbbbb" {
		t.Errorf("a: %v", a)
	}
	for _, want := range []string{"### Changes", "| build | `a` | `build-1-sha-aaaaaaa` | `build-2-sha-bbbbbbb` |",
		"| unchanged | `b` | `build-2-sha-bbbbbbb` | `build-2-sha-bbbbbbb` |", "**Plan:** 1 to build, 0 to promote, 1 unchanged."} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}

	// The values hold this run's image everywhere: nothing delivers.
	if err := os.WriteFile(values, []byte("services:\n  a-s:\n    tag: build-3-sha-ccccccc\n  b-s:\n    tag: build-3-sha-ccccccc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, summary = plan("build-3-sha-ccccccc")
	if got["deliver"] != "false" || got["changes"] != "0" || got["matrix"] != "[]" {
		t.Errorf("no changes: %v", got)
	}
	if !strings.Contains(summary, "**No changes:** staging runs every image already.") {
		t.Errorf("summary:\n%s", summary)
	}

	// Online without a registry says how to go on.
	if err := run([]string{"plan", "--services-file", file, "--branch", "dev", "--gitops-dir", clone}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "--offline") {
		t.Errorf("no registry: %v", err)
	}
}

func TestPlan_DirectPushDeliversNowhere(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(file, []byte(`{"services": [{"name": "a"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, summary := inGitHub(t, "plan", "--offline", "--services-file", file, "--branch", "main", "--merged=false")
	if got["deliver"] != "false" || got["matrix"] != "[]" || got["trigger"] == "" {
		t.Errorf("outputs: %v", got)
	}
	if want := "`main` delivers nowhere: not a merged pull or merge request"; !strings.Contains(summary, want) {
		t.Errorf("summary lacks %q:\n%s", want, summary)
	}
}

// --services-from gitops reads the services file from a clone of the GitOps
// repository: the repository's own, else its entries in the catalog.
// Without a token, a polyrepo delivers by its name.
func TestPlan_ServicesFromGitOps(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("WAAS_MERGED", "true")
	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "clone")
	catalog := `{"services": [{"repository": "shop", "name": "api"}, {"repository": "shop", "name": "web"}]}`
	for _, c := range []command.Command{
		command.Args("git", "init", "-q", "--bare", "-b", "main", origin),
		command.Args("git", "clone", "-q", origin, clone),
		{Shell: "mkdir -p services && printf '%s' '" + catalog + "' > services/services.json", Dir: clone},
		{Shell: "printf 'services: { dir: services, catalog: services }\\ndeliver: { dashboard_url: \"https://cd.example/{app}\" }\\n' > waas.yaml", Dir: clone},
		command.Args("git", "-C", clone, "add", "."),
		command.Args("git", "-C", clone, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "seed"),
		command.Args("git", "-C", clone, "push", "-q", "origin", "HEAD:main"),
	} {
		if err := command.Exec(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	plan := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(append([]string{"plan", "--ci", "plain", "--offline", "--branch", "main", "--repository", "shop",
			"--services-from", "gitops", "--services-dir", "services", "--catalog", "services", "--gitops-repo", origin}, args...), &out)
		return out.String(), err
	}

	t.Setenv("GIT_TOKEN", "t")
	out, err := plan()
	if err != nil || !strings.Contains(out, `"api"`) || !strings.Contains(out, `"web"`) {
		t.Errorf("from the catalog: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"source": "services/services.json"`) {
		t.Errorf("the source is named in the GitOps repository, not the clone:\n%s", out)
	}

	// The GitOps repository's waas.yaml says where the catalog is, and the
	// plan carries its settings to the deliveries.
	var viaConfig bytes.Buffer
	err = run([]string{"plan", "--ci", "plain", "--offline", "--branch", "main", "--repository", "shop",
		"--services-from", "gitops", "--services-dir", "", "--gitops-repo", origin}, &viaConfig)
	if err != nil || !strings.Contains(viaConfig.String(), `"web"`) || !strings.Contains(viaConfig.String(), `"dashboard_url": "https://cd.example/{app}"`) {
		t.Errorf("with the GitOps repository's waas.yaml: %v\n%s", err, viaConfig.String())
	}

	t.Setenv("GIT_TOKEN", "")
	if _, err := plan(); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Errorf("a monorepo without a token: %v", err)
	}
	if out, err := plan("--monorepo=false", "--service", "api"); err != nil || !strings.Contains(out, `"api"`) {
		t.Errorf("a polyrepo without a token, by name: %v\n%s", err, out)
	}
}

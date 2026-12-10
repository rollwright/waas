//go:build e2e

// Package e2e delivers with the waas binary as a CI does: plan, deliver
// each service, promote, notify. It needs git and Docker with buildx, pulls
// busybox, alpine and .NET's SDK image, and runs with make e2e.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	ggcr "github.com/google/go-containerregistry/pkg/registry"

	"github.com/rollwright/waas/internal/command"
)

// The GitOps repository's services file: web is a Dockerfile alone, with a
// test in its own image before the build, and after it one on the image and,
// with jig installed, one in a cluster; api restores a .NET project in the
// SDK's image, and runs a test there.
const servicesFile = `metadata:
  deliver_on: merged
  environments:
    - { name: staging, branch: dev, domain: shop-staging, build_configuration: Release }
    - { name: production, branch: main, domain: shop, build_configuration: Release }
repositories:
  shop:
    project: { type: dotnet, version: "9.0.x" }
services:
  - repository: shop
    name: web
    project: none
    dockerfile: Dockerfile.web
    tests:
      - { name: lint, run: "test -f Dockerfile.web", image: "alpine:3.20" }
      - { name: smoke, run: 'docker run --rm "$WAAS_IMAGE" cat /hello', phase: post_build }
%s  - repository: shop
    name: api
    directory: Api
    dockerfile: Dockerfile.api
    tests:
      - { name: sdk, run: "dotnet --version", image: project }
`

// jigTest is web's test in a cluster, with jig installed.
const jigTest = "      - { name: cluster, jig: test/jig.yaml, phase: post_build }\n"

// jigFile runs the image WaaS built in jig's cluster: -s loads it, and the
// check runs it by the name WaaS gives it.
const jigFile = `name: web
checks:
  - name: the image runs in the cluster
    timeout: 120s
    commands:
      - run: |
          kubectl run web --image="$WAAS_IMAGE" --image-pull-policy=Never --restart=Never
          kubectl wait --for=condition=Ready pod/web --timeout=60s
          kubectl logs web | grep -x hi
`

const stagingValues = `services:
  # the web front
  web-shop-staging:
    tag: old
  api-shop-staging:
    tag: old
`

const productionValues = `services:
  web-shop:
    tag: old
  api-shop:
    tag: old
`

// world is one delivery setup: the waas binary, a registry, the GitOps
// repository and the service repository.
type world struct {
	t                     *testing.T
	waas, gitops, shop    string
	registry, dir, docker string
	// jig says jig is installed: web is tested in a cluster too.
	jig bool
	// logs are each service's last delivery's output.
	logs map[string]string
}

func TestDeliver(t *testing.T) {
	w := setup(t)

	// A merged pull request into dev builds both services, and writes only
	// their tags.
	plan := w.plan("dev", 7)
	if got := actions(t, plan); got["web"] != "build" || got["api"] != "build" {
		t.Fatalf("dev plans %v", got)
	}
	for _, s := range []string{"web", "api"} {
		if out, err := w.deliver(plan, s, 7); err != nil {
			t.Fatalf("deliver %s: %v\n%s", s, err, out)
		}
	}
	tag := "build-7-sha-" + w.short()
	staging := w.values("staging")
	if w.jig {
		w.ran("web", "cluster")
	}
	if !strings.Contains(staging, "  # the web front\n  web-shop-staging:\n    tag: "+tag+"\n") || !strings.Contains(staging, "api-shop-staging:\n    tag: "+tag) {
		t.Errorf("staging values:\n%s", staging)
	}
	if _, err := os.Stat(filepath.Join(w.shop, "Api", "obj", "project.assets.json")); err != nil {
		t.Errorf("the restore ran in the SDK's image: %v", err)
	}
	w.result("web", "built", "success")

	// The same commit on main promotes what staging built.
	w.git(w.shop, "branch", "-f", "main", "HEAD")
	plan = w.plan("main", 8)
	if got := actions(t, plan); got["web"] != "promote" || got["api"] != "promote" {
		t.Fatalf("main plans %v", got)
	}
	for _, s := range []string{"web", "api"} {
		if out, err := w.deliver(plan, s, 8); err != nil {
			t.Fatalf("promote %s: %v\n%s", s, err, out)
		}
	}
	if prod := w.values("production"); strings.Count(prod, "tag: "+tag) != 2 {
		t.Errorf("production values:\n%s", prod)
	}
	w.result("web", "promoted", "success")
	if !w.tagged("web-shop", tag) {
		t.Error("the promoted image is not in the registry")
	}

	// Run again: nothing changes.
	if got := actions(t, w.plan("main", 9)); got["web"] != "unchanged" || got["api"] != "unchanged" {
		t.Errorf("a re-run plans %v", got)
	}

	// A failed test after the build: nothing pushed, nothing written.
	w.write(w.shop, "Dockerfile.web", "FROM busybox:1.36\nRUN echo hi > /other\n")
	w.git(w.shop, "checkout", "-q", "dev")
	w.git(w.shop, "commit", "-q", "-am", "Merge pull request #2 from acme/break")
	plan = w.plan("dev", 10)
	if out, err := w.deliver(plan, "web", 10); err == nil || !strings.Contains(out, "smoke failed") {
		t.Fatalf("a failing post_build test delivered: %v\n%s", err, out)
	}
	w.result("web", "", "failure")
	failed := "build-10-sha-" + w.short()
	if w.tagged("web-shop-staging", failed) {
		t.Error("an image whose test failed was pushed")
	}
	if strings.Contains(w.values("staging"), failed) {
		t.Error("an image whose test failed was written")
	}

	// One notice for the run.
	var posted []byte
	slack := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		posted, _ = io.ReadAll(r.Body)
	}))
	defer slack.Close()
	if out, log, err := w.waasRun(w.shop, []string{"SLACK_WEBHOOK_URL=" + slack.URL}, "notify", "--results", filepath.Join(w.dir, "results")); err != nil {
		t.Fatalf("notify: %v\n%s%s", err, out, log)
	}
	if !strings.Contains(string(posted), "web-shop-staging") || !strings.Contains(string(posted), "failed") {
		t.Errorf("the notice: %s", posted)
	}
}

func setup(t *testing.T) *world {
	for _, tool := range []string{"git", "docker"} {
		if !command.Succeeds(context.Background(), command.Args(tool, "--version")) {
			t.Skipf("%s not installed", tool)
		}
	}
	dir := t.TempDir()
	w := &world{t: t, dir: dir, waas: filepath.Join(dir, "waas"), gitops: filepath.Join(dir, "gitops.git"),
		shop: filepath.Join(dir, "shop"), docker: filepath.Join(dir, "docker")}
	_, here, _, _ := runtime.Caller(0)
	build := command.Args("go", "build", "-o", w.waas, "./cmd/waas")
	build.Dir = filepath.Join(filepath.Dir(here), "..")
	if err := command.Exec(context.Background(), build); err != nil {
		t.Fatalf("building waas: %v", err)
	}
	// Docker reaches a registry on 127.0.0.1 over plain HTTP.
	srv := httptest.NewServer(ggcr.New(ggcr.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(srv.Close)
	w.registry = strings.TrimPrefix(srv.URL, "http://")
	if err := os.MkdirAll(w.docker, 0o755); err != nil {
		t.Fatal(err)
	}
	tests := ""
	if w.jig = command.Succeeds(context.Background(), command.Args("jig", "version")); w.jig {
		tests = jigTest
	} else {
		t.Log("jig is not installed: web is not tested in a cluster")
	}

	seed := filepath.Join(dir, "seed")
	w.write(seed, "services/services.yaml", fmt.Sprintf(servicesFile, tests))
	w.write(seed, "environment/staging/values.yaml", stagingValues)
	w.write(seed, "environment/production/values.yaml", productionValues)
	w.git(seed, "init", "-q", "-b", "main")
	w.git(seed, "add", ".")
	w.git(seed, "commit", "-q", "-m", "seed")
	w.git(dir, "clone", "-q", "--bare", seed, w.gitops)

	w.write(w.shop, "Dockerfile.web", "FROM busybox:1.36\nRUN echo hi > /hello\nCMD [\"sh\", \"-c\", \"cat /hello && sleep 3600\"]\n")
	w.write(w.shop, "test/jig.yaml", jigFile)
	w.write(w.shop, "Api/Api.csproj", `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net9.0</TargetFramework><OutputType>Exe</OutputType></PropertyGroup></Project>`)
	w.write(w.shop, "Api/Program.cs", `System.Console.WriteLine("api");`)
	// The image takes what the restore wrote: it fails to build without it.
	w.write(w.shop, "Dockerfile.api", "FROM busybox:1.36\nARG ASPNETCORE_ENVIRONMENT\nRUN echo \"$ASPNETCORE_ENVIRONMENT\" > /env\nCOPY Api/obj/project.assets.json /assets.json\n")
	w.write(w.shop, ".gitignore", "Api/obj/\n")
	w.git(w.shop, "init", "-q", "-b", "dev")
	w.git(w.shop, "add", ".")
	w.git(w.shop, "commit", "-q", "-m", "Merge pull request #1 from acme/start")
	return w
}

// plan plans a merged push to branch in run, and returns the plan's file.
func (w *world) plan(branch string, run int) string {
	w.t.Helper()
	out, log, err := w.waasRun(w.shop, []string{"WAAS_RUN=" + strconv.Itoa(run)}, "plan", "--branch", branch, "--merged", "true",
		"--services-from", "gitops", "--services-dir", "services", "--catalog", "services",
		"--gitops-repo", w.gitops, "--insecure", "--secrets-from", "env")
	if err != nil {
		w.t.Fatalf("plan %s: %v\n%s", branch, err, log)
	}
	file := filepath.Join(w.dir, "plan-"+strconv.Itoa(run)+".json")
	w.write(w.dir, filepath.Base(file), out)
	return file
}

// deliver delivers service of plan, its result in results/<service>.json.
// It returns what waas printed.
func (w *world) deliver(plan, service string, run int) (string, error) {
	out, log, err := w.waasRun(w.shop, []string{"WAAS_RUN=" + strconv.Itoa(run)}, "deliver", "--plan", plan, "--service", service,
		"--gitops-repo", w.gitops, "--insecure", "--secrets-from", "env",
		"--result", filepath.Join(w.dir, "results", service+".json"))
	if w.logs == nil {
		w.logs = map[string]string{}
	}
	w.logs[service] = out + log
	return out + log, err
}

// gitEnv is who commits, and no configuration of the machine's.
var gitEnv = map[string]string{
	"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
	"GIT_AUTHOR_NAME": "e2e", "GIT_AUTHOR_EMAIL": "e2e@example.com",
	"GIT_COMMITTER_NAME": "e2e", "GIT_COMMITTER_EMAIL": "e2e@example.com",
}

// waasRun runs waas in dir as a plain CI would, with extra environment:
// the CI's own variables, and the secrets' sources, are blanked.
func (w *world) waasRun(dir string, extra []string, args ...string) (stdout, stderr string, err error) {
	env := map[string]string{
		"WAAS_REPOSITORY": "shop", "GIT_TOKEN": "unused", "ARTIFACT_REGISTRY": w.registry + "/e2e",
		"DOCKER_CONFIG": w.docker, "XDG_CACHE_HOME": filepath.Join(w.dir, "cache"),
		// jig's cache and its cluster's context stay in the run.
		"HOME": filepath.Join(w.dir, "home"), "KUBECONFIG": filepath.Join(w.dir, "kubeconfig"),
	}
	for k, v := range gitEnv {
		env[k] = v
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		for _, prefix := range []string{"GITHUB_", "GITLAB_", "CI_", "SLACK_", "VAULT_", "WAAS_"} {
			if _, set := env[k]; strings.HasPrefix(k, prefix) && !set {
				env[k] = ""
			}
		}
	}
	for _, kv := range extra {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	c := command.Args(w.waas, append([]string{"--ci", "plain"}, args...)...)
	c.Dir, c.Env = dir, env
	r, err := command.Run(context.Background(), c)
	if err == nil {
		err = r.Err()
	}
	// With -v, every run shows: what was planned, built, promoted and tested.
	w.t.Logf("$ waas %s\n%s%s", strings.Join(args, " "), r.Stdout, r.Stderr)
	return r.Stdout, r.Stderr, err
}

// ran checks deliver's log for test, passed.
func (w *world) ran(service, test string) {
	w.t.Helper()
	if !strings.Contains(w.logs[service], "✅ "+test+" passed") {
		w.t.Errorf("%s's test %s didn't pass:\n%s", service, test, w.logs[service])
	}
}

// values is environment's values file in the GitOps repository, as pushed.
func (w *world) values(environment string) string {
	w.t.Helper()
	out, err := command.Output(context.Background(), command.Args("git", "--git-dir", w.gitops, "show", "main:environment/"+environment+"/values.yaml"))
	if err != nil {
		w.t.Fatalf("reading %s: %v", environment, err)
	}
	return out
}

// result checks service's result file.
func (w *world) result(service, outcome, status string) {
	w.t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.dir, "results", service+".json"))
	if err != nil {
		w.t.Fatal(err)
	}
	var r struct{ Outcome, Status string }
	if err := json.Unmarshal(raw, &r); err != nil || r.Outcome != outcome || r.Status != status {
		w.t.Errorf("%s's result %s, %v; want %s, %s", service, raw, err, outcome, status)
	}
}

// tagged says the registry holds repo:tag.
func (w *world) tagged(repo, tag string) bool {
	res, err := http.Get("http://" + w.registry + "/v2/e2e/" + repo + "/manifests/" + tag)
	if err != nil {
		w.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// short is the service repository's commit, as tags name it.
func (w *world) short() string {
	return strings.TrimSpace(w.git(w.shop, "rev-parse", "--short=7", "HEAD"))
}

func (w *world) git(dir string, args ...string) string {
	w.t.Helper()
	c := command.Args("git", args...)
	c.Dir, c.Env = dir, gitEnv
	out, err := command.Output(context.Background(), c)
	if err != nil {
		w.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func (w *world) write(dir, name, content string) {
	w.t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// actions is what plan says each service will do.
func actions(t *testing.T, plan string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Services []map[string]any `json:"services"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("%s: %v", plan, err)
	}
	got := map[string]string{}
	for _, s := range p.Services {
		name, _ := s["name"].(string)
		action, _ := s["action"].(string)
		got[name] = action
	}
	return got
}

package tests

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/command"
	"github.com/rollwright/waas/internal/services"
)

func TestCommandFor(t *testing.T) {
	root := t.TempDir()
	o := Options{Root: root, Service: "api", Image: "reg/api:1", Jig: "/bin/jig"}

	run := CommandFor(services.Test{Name: "unit", Run: "go test ./...", Phase: services.PreBuild, Directory: "src"}, o)
	if want := []string{"sh", "-c", "go test ./..."}; !reflect.DeepEqual(run.Args, want) {
		t.Errorf("run args = %v", run.Args)
	}
	if run.Dir != filepath.Join(root, "src") {
		t.Errorf("run dir = %s", run.Dir)
	}
	wantEnv := []string{"WAAS_TEST=unit", "WAAS_PHASE=pre_build", "WAAS_SERVICE=api", "WAAS_IMAGE=reg/api:1"}
	if !reflect.DeepEqual(run.Env, wantEnv) {
		t.Errorf("env = %v", run.Env)
	}

	jig := CommandFor(services.Test{Name: "smoke", Jig: "test/jig.yaml", Phase: services.PostBuild}, o)
	if want := []string{"/bin/jig", "run", filepath.Join(root, "test/jig.yaml"), "-s", "reg/api:1"}; !reflect.DeepEqual(jig.Args, want) {
		t.Errorf("jig args = %v", jig.Args)
	}
	if jig.Dir != root {
		t.Errorf("jig dir = %s", jig.Dir)
	}

	o.Image, o.Jig = "", ""
	if got := CommandFor(services.Test{Name: "s", Jig: "j.yaml"}, o).Args; got[0] != "jig" || len(got) != 3 {
		t.Errorf("no image, default jig: %v", got)
	}
}

func TestCheck(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "jig.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ok := []services.Test{
		{Name: "a", Run: "x", Directory: "src"},
		{Name: "b", Jig: "jig.yaml", Phase: services.PostBuild},
	}
	if err := Check(Options{Root: root}, ok); err != nil {
		t.Errorf("present: %v", err)
	}
	err := Check(Options{Root: root}, []services.Test{
		{Name: "a", Run: "x", Directory: "nope"},
		{Name: "b", Jig: "missing.yaml", Phase: services.PostBuild},
		{Name: "c", Jig: "src"},
	})
	for _, want := range []string{"test a: directory nope", "test b: jig file missing.yaml", "test c: jig file src"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
}

func TestRun(t *testing.T) {
	all := []services.Test{
		{Name: "unit", Run: "ok", Phase: services.PreBuild},
		{Name: "flaky", Run: "fail", Phase: services.PreBuild, ContinueOnError: true},
		{Name: "smoke", Jig: "j.yaml", Phase: services.PostBuild},
		{Name: "lint", Run: "fail", Phase: services.PreBuild},
		{Name: "last", Run: "ok", Phase: services.PreBuild},
	}
	var ran []string
	defer command.Fake(func(c command.Command) command.Result {
		last := c.Args[len(c.Args)-1]
		ran = append(ran, last)
		if last == "fail" {
			return command.Result{ExitCode: 1}
		}
		return command.Result{}
	})()
	var out bytes.Buffer
	results, err := Run(context.Background(), all, Options{Phase: services.PreBuild, Out: &out})
	if err == nil || err.Error() != "pre_build tests failed: lint" {
		t.Errorf("err = %v", err)
	}
	if want := []string{"ok", "fail", "fail", "ok"}; !reflect.DeepEqual(ran, want) {
		t.Errorf("ran %v: every pre_build test, in order, after a failure too", ran)
	}
	if len(results) != 4 || !results[1].Allowed() || !results[2].Failed() || results[2].Allowed() || results[3].Failed() {
		t.Errorf("results = %+v", results)
	}
	for _, want := range []string{"✅ unit passed", "⚠️ flaky failed, continuing on error", "❌ lint failed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}

	ran = nil
	if _, err := Run(context.Background(), all, Options{Phase: services.PostBuild}); err != nil || len(ran) != 1 {
		t.Errorf("post_build: ran %v, err %v", ran, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, all, Options{Phase: services.PreBuild}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestRun_Process(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	_, err := Run(context.Background(), []services.Test{
		{Name: "env", Run: `test "$WAAS_IMAGE" = img && echo "in $(basename "$PWD")"`, Phase: services.PostBuild},
	}, Options{Root: root, Phase: services.PostBuild, Image: "img", Jig: "true", Out: &out})
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "in "+filepath.Base(root)) {
		t.Errorf("output: %s", out.String())
	}
}

// Where each test runs: a run test in its image, the project's for
// "project" or a pre_build test, else on the runner; a jig test on the
// runner.
func TestToolchainFor(t *testing.T) {
	o := Options{Root: "/repo", Toolchain: build.Toolchain{Image: "sdk:9.0", Home: "/h"}}
	project := build.Toolchain{Image: "sdk:9.0", Root: "/repo", Home: "/h"}
	for _, tc := range []struct {
		test services.Test
		want build.Toolchain
	}{
		{services.Test{Name: "unit", Run: "dotnet test", Phase: services.PreBuild}, project},
		{services.Test{Name: "smoke", Run: "./smoke.sh", Phase: services.PostBuild}, build.Toolchain{}},
		{services.Test{Name: "contract", Run: "dotnet test", Phase: services.PostBuild, Image: "project"}, project},
		{services.Test{Name: "lint", Run: "hadolint Dockerfile", Phase: services.PreBuild, Image: "hadolint/hadolint"},
			build.Toolchain{Image: "hadolint/hadolint", Root: "/repo", Home: "/h"}},
		{services.Test{Name: "k8s", Jig: "j.yaml", Phase: services.PreBuild}, build.Toolchain{}},
	} {
		if got, err := ToolchainFor(tc.test, o); err != nil || got != tc.want {
			t.Errorf("%s: %+v, %v; want %+v", tc.test.Name, got, err, tc.want)
		}
	}

	// A project without a toolchain: pre_build tests run on the runner, and
	// one in the project's image can't run, which Check says first.
	none := Options{Root: t.TempDir()}
	if got, err := ToolchainFor(services.Test{Name: "unit", Run: "make", Phase: services.PreBuild}, none); err != nil || got.Image != "" {
		t.Errorf("no toolchain: %+v, %v", got, err)
	}
	err := Check(none, []services.Test{{Name: "contract", Run: "make", Phase: services.PostBuild, Image: "project"}})
	if err == nil || !strings.Contains(err.Error(), "test contract runs in the project's image, and the project has none") {
		t.Errorf("check: %v", err)
	}
}

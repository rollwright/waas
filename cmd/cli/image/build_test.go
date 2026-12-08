package image

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/command"
)

// imageBuild runs waas image build with args as GitHub Actions, the
// commands faked: a test command fails when testFails; returns what ran.
func imageBuild(t *testing.T, testFails bool, args ...string) ([]string, error) {
	t.Helper()
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary"))
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "out"))
	var ran []string
	defer command.Fake(func(c command.Command) command.Result {
		line := strings.Join(c.Args, " ")
		ran = append(ran, line)
		if testFails && c.Args[0] == "sh" {
			return command.Result{ExitCode: 1}
		}
		return command.Result{}
	})()
	cmd := Command(func() ci.Context { return ci.GitHub{} })
	cmd.SetArgs(append([]string{"build"}, args...))
	cmd.SetOut(io.Discard)
	cmd.SetErr(&bytes.Buffer{})
	return ran, cmd.Execute()
}

func TestImageBuild(t *testing.T) {
	const ref = "reg.example/p/web:build-1-sha-aaaaaaa"
	ran, err := imageBuild(t, false, ref, "--type", "nx", "--nx-project", "web", "--build-arg", "NX_PROJECT=site", "--build-arg", "X=1",
		"--secret", "id=github_token,env=T", "--target", "api")
	if err != nil {
		t.Fatal(err)
	}
	want := "docker buildx build --push --progress=plain -t " + ref + " -f Dockerfile --target api --build-arg NX_PROJECT=site --build-arg X=1 --secret id=github_token,env=T ."
	if len(ran) != 2 || ran[0] != "docker buildx version" || ran[1] != want {
		t.Errorf("ran:\n%s\nwant %s", strings.Join(ran, "\n"), want)
	}

	// post_build tests: loaded, tested, then pushed.
	tests := `[{"name":"smoke","run":"true","phase":"post_build"},{"name":"unit","run":"true","phase":"pre_build"}]`
	ran, err = imageBuild(t, false, ref, "--tests", tests)
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 4 || !strings.HasPrefix(ran[1], "docker buildx build --load ") || ran[2] != "sh -c true" || ran[3] != "docker push "+ref {
		t.Errorf("post_build:\n%s", strings.Join(ran, "\n"))
	}
	// A failing test: not pushed.
	ran, err = imageBuild(t, true, ref, "--tests", tests)
	if err == nil || !strings.Contains(err.Error(), "not pushed") || strings.Contains(strings.Join(ran, "\n"), "docker push") {
		t.Errorf("failing test: %v\n%s", err, strings.Join(ran, "\n"))
	}
	// A test path that isn't there fails before the build.
	ran, err = imageBuild(t, false, ref, "--tests", `[{"name":"e2e","jig":"missing.yaml","phase":"post_build"}]`, "--root", t.TempDir())
	if err == nil || len(ran) != 0 {
		t.Errorf("missing path: ran %v, %v", ran, err)
	}
	if _, err := imageBuild(t, false, ref, "--build-arg", "novalue"); err == nil {
		t.Error("a build arg without =: no error")
	}
}

func TestImageBuild_Log(t *testing.T) {
	log := filepath.Join(t.TempDir(), "build.log")
	if _, err := imageBuild(t, false, "reg.example/p/web:1", "--log", log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(log); err != nil {
		t.Errorf("no log: %v", err)
	}
}

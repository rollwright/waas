package build

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/command"
)

// run runs waas build with args as GitHub Actions, commands faked by fake;
// it returns the summary and the error.
func run(t *testing.T, fake func(command.Command) command.Result, args ...string) (string, error) {
	t.Helper()
	summary := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // the toolchain's HOME
	defer command.Fake(fake)()
	cmd := Command(func() ci.Context { return ci.GitHub{} })
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	raw, _ := os.ReadFile(summary)
	return string(raw), err
}

func TestBuild(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dist", "apps", "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	var ran []string
	ok := func(c command.Command) command.Result {
		ran = append(ran, strings.Join(c.Args, " "))
		return command.Result{}
	}
	if _, err := run(t, ok, "--type", "nx", "--nx-project", "web", "--environment", "staging", "--root", root); err != nil {
		t.Fatal(err)
	}
	// Each command runs in Node's image, in the repository mounted at /src.
	if len(ran) != 2 || !strings.HasPrefix(ran[1], "docker run --rm -v "+root+":/src -w /src ") ||
		!strings.HasSuffix(ran[1], " node:22 npx nx build web --configuration=staging") {
		t.Errorf("ran %v", ran)
	}

	fail := func(c command.Command) command.Result {
		if slices.Contains(c.Args, "npx") {
			return command.Result{Command: "npx nx build web", ExitCode: 1, Output: "compiling\nError: Cannot find module 'x'\n"}
		}
		return command.Result{}
	}
	summary, err := run(t, fail, "--type", "nx", "--nx-project", "web", "--environment", "staging", "--root", root)
	if err == nil || !strings.Contains(summary, "## ❌ nx build failed") || !strings.Contains(summary, "Error: Cannot find module 'x'") || strings.Contains(summary, "compiling") {
		t.Errorf("failure: %v\n%s", err, summary)
	}

	// The token comes from the environment, never a flag.
	t.Setenv("WAAS_PACKAGE_TOKEN", "tok")
	if err := os.MkdirAll(filepath.Join(root, "Api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Api", "Api.csproj"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var env map[string]string
	if _, err := run(t, func(c command.Command) command.Result { env = c.Env; return command.Result{} },
		"--type", "dotnet", "--directory", "Api", "--root", root, "--nuget-source", "acme"); err != nil {
		t.Fatal(err)
	}
	if env["NuGetPackageSourceCredentials_acme"] != "Username=github;Password=tok" {
		t.Errorf("credentials: %v", env)
	}
	ran = nil
	if _, err := run(t, ok, "--type", "python"); err != nil || ran != nil {
		t.Errorf("no project build: ran %v, %v", ran, err)
	}
}

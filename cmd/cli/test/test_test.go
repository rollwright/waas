package test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
)

// run runs waas test with args, reporting to GitHub Actions as the
// environment describes it.
func run(args []string, stdout io.Writer) error {
	cmd := Command(func() ci.Context { return ci.GitHub{} })
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(io.Discard)
	return cmd.Execute()
}

func TestTest(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary"))
	root := t.TempDir()
	file := filepath.Join(root, "s.json")
	doc := `{"services": [{"name": "api", "tests": [
	  {"name": "unit", "run": "echo unit-ran"},
	  {"name": "smoke", "jig": "test/jig.yaml", "phase": "post_build"}
	]}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	err := run([]string{"--phase", "pre_build", "-f", file, "--service", "api", "--root", root}, &stdout)
	if err == nil || !strings.Contains(err.Error(), "jig file test/jig.yaml is not in the repository") {
		t.Errorf("a missing post_build file fails pre_build: %v", err)
	}
	if strings.Contains(stdout.String(), "unit-ran") {
		t.Error("ran a test before checking every path")
	}

	if err := os.MkdirAll(filepath.Join(root, "test"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "test", "jig.yaml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := run([]string{"--phase", "pre_build", "-f", file, "--service", "api", "--root", root}, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "unit-ran") || strings.Contains(stdout.String(), "smoke") {
		t.Errorf("pre_build output:\n%s", stdout.String())
	}
	summary, _ := os.ReadFile(os.Getenv("GITHUB_STEP_SUMMARY"))
	if !strings.Contains(string(summary), "| `unit` | ✅ passed |") {
		t.Errorf("summary:\n%s", summary)
	}

	stdout.Reset()
	err = run([]string{"--phase", "post_build", "--tests", `[{"name": "smoke", "jig": "test/jig.yaml", "phase": "post_build"}]`,
		"--root", root, "--jig", "false"}, &stdout)
	if err == nil || err.Error() != "post_build tests failed: smoke" {
		t.Errorf("post_build from --tests: %v\n%s", err, stdout.String())
	}

	for args, want := range map[string]string{
		"--phase deploy --tests []":                       "--phase is pre_build or post_build",
		"--phase pre_build":                               "--tests, or --service with -f",
		"--phase pre_build -f " + file + " --service web": `no service named "web"`,
	} {
		if err := run(strings.Fields(args), io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

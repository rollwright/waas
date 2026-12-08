package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// outputs runs args with GITHUB_OUTPUT set and returns the outputs written.
func outputs(t *testing.T, args ...string) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_OUTPUT", path)
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary"))
	var stdout bytes.Buffer
	if err := run(args, &stdout); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	lines := strings.Split(string(raw), "\n")
	for i := 0; i < len(lines); i++ {
		key, delim, ok := strings.Cut(lines[i], "<<")
		if !ok {
			continue
		}
		var val []string
		for i++; i < len(lines) && lines[i] != delim; i++ {
			val = append(val, lines[i])
		}
		out[key] = strings.Join(val, "\n")
	}
	return out
}

func TestPlan_Outputs(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.json")
	doc := `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "domain": "s"}, {"name": "live", "branch": "main", "domain": "l", "build_configuration": "Production"}]},
	  "services": [{"name": "a"}, {"name": "b", "environments": ["staging"]}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	got := outputs(t, "plan", "-f", file, "--branch", "main")
	for k, want := range map[string]string{
		"deploy": "true", "environment": "live", "domain": "l", "config": "Production",
		"promote_from_environment": "staging", "promote_from_domain": "s",
		// Each service carries where its image is written (gitops) and read for promotion (gitops_from).
		"matrix": `[{` +
			`"gitops":{"path":"environment/live","key":".\"services\".\"a-l\"","tag":".\"services\".\"a-l\".\"tag\""},` +
			`"gitops_from":{"path":"environment/staging","key":".\"services\".\"a-s\"","tag":".\"services\".\"a-s\".\"tag\""},` +
			`"name":"a"}]`,
		"monorepo": "true", "staging-services": `[{"name":"a"},{"environments":["staging"],"name":"b"}]`,
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	// The branch defaults to GITHUB_REF_NAME.
	t.Setenv("GITHUB_REF_NAME", "dev")
	if got := outputs(t, "plan", "-f", file); got["environment"] != "staging" {
		t.Errorf("from GITHUB_REF_NAME: %v", got["environment"])
	}
}

func TestPlan_GitOpsSummary(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "s.json")
	doc := `{"metadata": {"environments": [{"name": "live", "branch": "main", "domain": "l",
	    "values": {"path": "clusters/{environment}/apps.yaml", "image": {"ref": "image"}}}]},
	  "services": [{"name": "a"}, {"name": "b", "values": {"key": "apps.{name}", "image": {"repository": "image.repository", "tag": "image.tag", "digest": "image.digest"}}}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	summary := filepath.Join(dir, "summary")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(dir, "out"))
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	if err := run([]string{"plan", "-f", file, "--branch", "main"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| `a` | `clusters/live/apps.yaml` | `services.a-l` | full image |",
		"| `b` | `clusters/live/apps.yaml` | `apps.b` | repository, tag and digest |",
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("summary lacks %q:\n%s", want, raw)
		}
	}
}

func TestPlan_SigningOutputs(t *testing.T) {
	dir := t.TempDir()
	write := func(signing string) string {
		f := filepath.Join(dir, "s.json")
		doc := `{"metadata": {` + signing + `}, "services": [{"name": "a"}]}`
		if err := os.WriteFile(f, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	got := outputs(t, "plan", "-f", write(`"signing": {"key": "gcpkms://k"}`), "--branch", "main")
	if got["signing_key"] != "gcpkms://k" || got["signing_keyless"] != "" {
		t.Errorf("key: %v", got)
	}
	got = outputs(t, "plan", "-f", write(`"signing": {"keyless": {"enabled": true}}`), "--branch", "main")
	if got["signing_keyless"] != "true" || got["signing_identity"] != "^https://github.com/" || got["signing_issuer"] != "https://token.actions.githubusercontent.com" {
		t.Errorf("keyless: %v", got)
	}
	got = outputs(t, "plan", "-f", write(`"default_environments": ["staging", "production"]`), "--branch", "main")
	if got["signing_key"] != "" || got["signing_keyless"] != "" {
		t.Errorf("unsigned: %v", got)
	}
}

// run runs the waas command with args, its output into stdout.
func run(args []string, stdout io.Writer) error {
	cmd := Command()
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
	err := run([]string{"test", "--phase", "pre_build", "-f", file, "--service", "api", "--root", root}, &stdout)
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
	if err := run([]string{"test", "--phase", "pre_build", "-f", file, "--service", "api", "--root", root}, &stdout); err != nil {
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
	err = run([]string{"test", "--phase", "post_build", "--tests", `[{"name": "smoke", "jig": "test/jig.yaml", "phase": "post_build"}]`,
		"--root", root, "--jig", "false"}, &stdout)
	if err == nil || err.Error() != "post_build tests failed: smoke" {
		t.Errorf("post_build from --tests: %v\n%s", err, stdout.String())
	}

	for args, want := range map[string]string{
		"test --phase deploy --tests []":                       "--phase is pre_build or post_build",
		"test --phase pre_build":                               "--tests, or --service with -f",
		"test --phase pre_build -f " + file + " --service web": `no service named "web"`,
	} {
		if err := run(strings.Fields(args), io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

func TestPlain(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("WAAS_BRANCH", "main")
	file := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(file, []byte(`{"services": [{"name": "a"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd := Command()
	cmd.SetArgs([]string{"plan", "-f", file})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"name": "production"`) {
		t.Errorf("the branch from WAAS_BRANCH routes to production:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "## Plan") {
		t.Errorf("plain prints the summary:\n%s", stderr.String())
	}
	if err := run([]string{"plan", "--ci", "travis", "-f", file}, io.Discard); err == nil || !strings.Contains(err.Error(), `unknown CI "travis"`) {
		t.Errorf("--ci travis: %v", err)
	}
}

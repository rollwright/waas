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
	out, _ := inGitHub(t, args...)
	return out
}

// inGitHub runs waas with args as GitHub Actions would: its step outputs,
// and the summary it wrote.
func inGitHub(t *testing.T, args ...string) (map[string]string, string) {
	t.Helper()
	path, summary := filepath.Join(t.TempDir(), "out"), filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_OUTPUT", path)
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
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
	written, _ := os.ReadFile(summary)
	return out, string(written)
}

func TestPlan_Outputs(t *testing.T) {
	// A merged pull request's push: what it plans is the test.
	t.Setenv("WAAS_MERGED", "true")
	dir := t.TempDir()
	file := filepath.Join(dir, "s.json")
	doc := `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "domain": "s"}, {"name": "live", "branch": "main", "domain": "l", "build_configuration": "Production"}]},
	  "services": [{"name": "a"}, {"name": "b", "environments": ["staging"]}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	got := outputs(t, "plan", "--offline", "-f", file, "--branch", "main")
	for k, want := range map[string]string{
		"deliver": "true", "environment": "live", "domain": "l", "config": "Production",
		"promote_from_environment": "staging", "promote_from_domain": "s",
		// Each service carries where its image is written (gitops) and read for promotion (gitops_from).
		"matrix": `[{"delivery_name":"a-l","delivery_name_from":"a-s",` +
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
	if got := outputs(t, "plan", "--offline", "-f", file); got["environment"] != "staging" {
		t.Errorf("from GITHUB_REF_NAME: %v", got["environment"])
	}
}

// --secrets-from loads only for an online plan of a push that delivers:
// here the environment, missing $ARTIFACT_REGISTRY.
func TestPlan_Secrets(t *testing.T) {
	t.Setenv("WAAS_MERGED", "true")
	t.Setenv("ARTIFACT_REGISTRY", "")
	t.Setenv("GIT_TOKEN", "t")
	file := filepath.Join(t.TempDir(), "s.json")
	doc := `{"metadata": {"environments": [{"name": "live", "branch": "main", "domain": "l"}]}, "services": [{"name": "a"}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := func(args ...string) error {
		return run(append([]string{"plan", "--ci", "plain", "-f", file, "--secrets-from", "env"}, args...), io.Discard)
	}
	if err := plan("--branch", "main"); err == nil || err.Error() != "the environment has no ARTIFACT_REGISTRY" {
		t.Errorf("online: %v", err)
	}
	if err := plan("--branch", "main", "--offline"); err != nil {
		t.Errorf("offline loads nothing: %v", err)
	}
	if err := plan("--branch", "feature"); err != nil {
		t.Errorf("a push that delivers nowhere loads nothing: %v", err)
	}
}

func TestPlan_GitOpsSummary(t *testing.T) {
	// A merged pull request's push: what it plans is the test.
	t.Setenv("WAAS_MERGED", "true")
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
	if err := run([]string{"plan", "--offline", "-f", file, "--branch", "main"}, &bytes.Buffer{}); err != nil {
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
	got := outputs(t, "plan", "--offline", "-f", write(`"signing": {"key": "gcpkms://k"}`), "--branch", "main")
	if got["signing_key"] != "gcpkms://k" || got["signing_keyless"] != "" {
		t.Errorf("key: %v", got)
	}
	got = outputs(t, "plan", "--offline", "-f", write(`"signing": {"keyless": {"enabled": true}}`), "--branch", "main")
	if got["signing_keyless"] != "true" || got["signing_identity"] != "^https://github.com/" || got["signing_issuer"] != "https://token.actions.githubusercontent.com" {
		t.Errorf("keyless: %v", got)
	}
	got = outputs(t, "plan", "--offline", "-f", write(`"default_environments": ["staging", "production"]`), "--branch", "main")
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

func TestPlain(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("WAAS_BRANCH", "main")
	file := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(file, []byte(`{"services": [{"name": "a"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd := Command()
	cmd.SetArgs([]string{"plan", "--offline", "-f", file})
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

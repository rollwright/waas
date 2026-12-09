package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrigger(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.json")
	doc := `{"metadata": {"environments": [{"name": "staging", "branch": "dev", "deliver_on": "push"}, {"name": "production", "branch": "main"}]},
	  "services": [{"name": "a"}]}`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		branch, merged, deliver, environment, trigger string
	}{
		"staging takes every push": {"dev", "false", "true", "staging", "staging delivers on every push"},
		"a merged pull request":    {"main", "true", "true", "production", "production delivers on merged: this push is one"},
		"a direct push":            {"main", "false", "false", "production", "not a merged pull request: production delivers on merged"},
		"no environment":           {"feature/x", "true", "false", "", "no environment takes feature/x"},
	} {
		got := outputs(t, "trigger", "-f", file, "--branch", tc.branch, "--merged", tc.merged)
		if got["deliver"] != tc.deliver || got["environment"] != tc.environment || got["trigger"] != tc.trigger {
			t.Errorf("%s: %v", name, got)
		}
	}
	// $WAAS_MERGED stands in for --merged.
	t.Setenv("WAAS_MERGED", "true")
	if got := outputs(t, "trigger", "-f", file, "--branch", "main"); got["deliver"] != "true" {
		t.Errorf("WAAS_MERGED: %v", got)
	}
	if err := run([]string{"trigger", "-f", file, "--branch", "main", "--merged", "maybe"}, os.Stdout); err == nil {
		t.Error("--merged maybe")
	}
}

func TestPlan_DirectPushDeliversNowhere(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(file, []byte(`{"services": [{"name": "a"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, summary := inGitHub(t, "plan", "--offline", "-f", file, "--branch", "main", "--merged=false")
	if got["deliver"] != "false" || got["matrix"] != "[]" || got["trigger"] == "" {
		t.Errorf("outputs: %v", got)
	}
	if want := "`main` delivers nowhere: not a merged pull request"; !strings.Contains(summary, want) {
		t.Errorf("summary lacks %q:\n%s", want, summary)
	}
}

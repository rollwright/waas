package services

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Test is one of a service's tests, declared under "tests" on the service
// or its repository:
//
//	"tests": [
//	  { "name": "unit", "run": "go test ./..." },
//	  { "name": "smoke", "jig": "test/jig.yaml", "phase": "post_build", "continue_on_error": true }
//	]
//
// A test runs a shell command (run) or a jig file (jig), never both. phase
// says when: pre_build (the default) before anything is built, post_build
// once the image is built and loaded but not yet pushed, so a failed test
// never publishes an image. directory and jig are paths from the
// repository's root; the test runs in directory, the root when unset.
// continue_on_error reports a failure without failing the deployment.
//
// A service's tests are laid over its repository's by name: a service test
// named like a repository test replaces it, and the rest are kept.
type Test struct {
	Name            string `json:"name"`
	Run             string `json:"run,omitempty"`
	Jig             string `json:"jig,omitempty"`
	Phase           Phase  `json:"phase"`
	Directory       string `json:"directory,omitempty"`
	ContinueOnError bool   `json:"continue_on_error,omitempty"`
}

// Phase is when a test runs.
type Phase string

const (
	// PreBuild runs before anything is built.
	PreBuild Phase = "pre_build"
	// PostBuild runs on the built image, before it is pushed.
	PostBuild Phase = "post_build"
)

// Phases are the phases, in the order they run.
var Phases = []Phase{PreBuild, PostBuild}

var testKeys = []string{"name", "run", "jig", "phase", "directory", "continue_on_error"}

// parseTests reads a "tests" list at where (for messages). nil when v is
// unset.
func parseTests(where string, v any, add func(string, ...any)) []Test {
	if v == nil {
		return nil
	}
	list, isList := v.([]any)
	if !isList {
		add("%s must be a list", where)
		return nil
	}
	out := make([]Test, 0, len(list))
	seen := map[string]bool{}
	for i, it := range list {
		at := fmt.Sprintf("%s[%d]", where, i)
		obj, isObj := it.(map[string]any)
		if !isObj {
			add("%s must be an object", at)
			continue
		}
		t, ok := parseTest(at, obj, add)
		if !ok {
			continue
		}
		if seen[t.Name] {
			add("%s: another test is named %q", at, t.Name)
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	return out
}

// parseTest reads one test, its phase defaulted; ok is false when it is
// unusable.
func parseTest(at string, obj map[string]any, add func(string, ...any)) (Test, bool) {
	problems := 0
	bad := func(format string, args ...any) {
		problems++
		add(at+": "+format, args...)
	}
	for k := range obj {
		if !slices.Contains(testKeys, k) {
			bad("unknown field %q (%s)", k, strings.Join(testKeys, ", "))
		}
	}
	text := func(key string) string {
		v, set := obj[key]
		if !set || v == nil {
			return ""
		}
		s, isText := v.(string)
		if !isText {
			bad("%s must be text", key)
		}
		return s
	}
	t := Test{
		Name:      text("name"),
		Run:       text("run"),
		Jig:       text("jig"),
		Phase:     Phase(text("phase")),
		Directory: text("directory"),
	}
	if v, set := obj["continue_on_error"]; set && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			bad("continue_on_error must be true or false")
		}
		t.ContinueOnError = b
	}
	switch {
	case t.Name == "":
		bad("missing its name")
	case !segmentRE.MatchString(t.Name):
		bad("name %q: use letters, digits, _ and -", t.Name)
	}
	switch {
	case t.Run == "" && t.Jig == "":
		bad("set run (a command) or jig (a jig file)")
	case t.Run != "" && t.Jig != "":
		bad("set run or jig, not both")
	}
	if t.Phase == "" {
		t.Phase = PreBuild
	} else if !slices.Contains(Phases, t.Phase) {
		bad("phase %q: use %s or %s", t.Phase, PreBuild, PostBuild)
	}
	for key, p := range map[string]string{"jig": t.Jig, "directory": t.Directory} {
		if p == "" {
			continue
		}
		if err := checkRepoPath(p); err != nil {
			bad("%s: %v", key, err)
		}
	}
	return t, problems == 0
}

// checkRepoPath checks a path in the service's repository: relative and
// inside it.
func checkRepoPath(s string) error {
	if err := checkPath(s); err != nil {
		return fmt.Errorf("%q is not a relative path inside the repository of letters, digits, _, -, . and /", s)
	}
	return nil
}

// mergeTests lays over on base by name: over's test replaces base's of the
// same name, in base's place; the rest of over follow in their order.
func mergeTests(base, over []Test) []Test {
	out := make([]Test, 0, len(base)+len(over))
	used := map[string]bool{}
	for _, b := range base {
		if i := slices.IndexFunc(over, func(o Test) bool { return o.Name == b.Name }); i >= 0 {
			out = append(out, over[i])
			used[b.Name] = true
			continue
		}
		out = append(out, b)
	}
	for _, o := range over {
		if !used[o.Name] {
			out = append(out, o)
		}
	}
	return out
}

// TestsOf are e's tests as the file declares them. The file was checked
// when it was read, so a problem here is ignored.
func TestsOf(e Entry) []Test {
	return parseTests("tests", e["tests"], func(string, ...any) {})
}

// ParseTests reads tests given as JSON, such as a plan entry's "tests".
// Empty or null is none.
func ParseTests(raw string) ([]Test, error) {
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("tests are not JSON: %w", err)
	}
	inv := &Invalid{Path: "tests"}
	out := parseTests("tests", v, inv.add)
	if len(inv.Problems) > 0 {
		return nil, inv
	}
	return out, nil
}

// testsValue is tests as an entry holds them: decoded JSON, the shape the
// file's own fields have.
func testsValue(tests []Test) []any {
	raw, _ := json.Marshal(tests)
	var out []any
	_ = json.Unmarshal(raw, &out)
	return out
}

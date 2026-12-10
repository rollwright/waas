package services

import (
	"reflect"
	"strings"
	"testing"
)

func TestParse_TestsProblems(t *testing.T) {
	for name, tc := range map[string]struct{ tests, want string }{
		"not a list":      {`{}`, "expected a list, got an object"},
		"not an object":   {`["go test"]`, "expected an object, got text"},
		"no name":         {`[{"run": "x"}]`, "tests[0]: missing its name"},
		"bad name":        {`[{"name": "a b", "run": "x"}]`, `name "a b"`},
		"nothing to run":  {`[{"name": "a"}]`, "set run (a command) or jig (a jig file)"},
		"run and jig":     {`[{"name": "a", "run": "x", "jig": "j.yaml"}]`, "set run or jig, not both"},
		"phase":           {`[{"name": "a", "run": "x", "phase": "post_deliver"}]`, `phase "post_deliver": use pre_build or post_build`},
		"flag":            {`[{"name": "a", "run": "x", "continue_on_error": "yes"}]`, "continue_on_error must be true or false"},
		"unknown field":   {`[{"name": "a", "run": "x", "continueOnError": true}]`, `unknown field "continueOnError"`},
		"jig outside":     {`[{"name": "a", "jig": "../j.yaml"}]`, "jig:"},
		"absolute dir":    {`[{"name": "a", "run": "x", "directory": "/src"}]`, "directory:"},
		"jig in an image": {`[{"name": "a", "jig": "j.yaml", "image": "project"}]`, "image is for run"},
		"same name":       {`[{"name": "a", "run": "x"}, {"name": "a", "run": "y"}]`, `another test is named "a"`},
	} {
		t.Run(name, func(t *testing.T) {
			for _, doc := range []string{
				`{"services": [{"name": "s", "tests": ` + tc.tests + `}]}`,
				`{"repositories": {"r": {"tests": ` + tc.tests + `}}, "services": [{"name": "s"}]}`,
			} {
				_, err := Parse("s.json", []byte(doc))
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s: err = %v, want it to mention %q", doc, err, tc.want)
				}
			}
		})
	}
}

func TestWithDefaults_TestsMergeByName(t *testing.T) {
	f, err := Parse("s.json", []byte(`{
	  "repositories": {"r": {"tests": [
	    {"name": "unit", "run": "go test ./..."},
	    {"name": "lint", "run": "make lint"}
	  ]}},
	  "services": [
	    {"repository": "r", "name": "api", "tests": [
	      {"name": "lint", "run": "make lint-api", "continue_on_error": true},
	      {"name": "smoke", "jig": "test/jig.yaml", "phase": "post_build", "directory": "src/api"}
	    ]},
	    {"repository": "r", "name": "web"},
	    {"name": "alone"}
	  ]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	got := TestsOf(f.WithDefaults(f.Services[0]))
	want := []Test{
		{Name: "unit", Run: "go test ./...", Phase: PreBuild},
		{Name: "lint", Run: "make lint-api", Phase: PreBuild, ContinueOnError: true},
		{Name: "smoke", Jig: "test/jig.yaml", Phase: PostBuild, Directory: "src/api"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("api's tests = %+v\nwant %+v", got, want)
	}
	if got := TestsOf(f.WithDefaults(f.Services[1])); len(got) != 2 || got[1].Run != "make lint" {
		t.Errorf("web keeps the repository's tests: %+v", got)
	}
	if _, set := f.WithDefaults(f.Services[2])["tests"]; set {
		t.Error("a service with no tests gets none")
	}
	// Each phase is written out, so a workflow can read it.
	phases, _ := f.WithDefaults(f.Services[1])["tests"].([]any)
	if first, _ := phases[0].(map[string]any); first["phase"] != "pre_build" {
		t.Errorf("phase not filled in: %v", phases)
	}
}

func TestParseTests(t *testing.T) {
	for _, raw := range []string{"", "null"} {
		if got, err := ParseTests(raw); err != nil || got != nil {
			t.Errorf("%q: %v, %v; want none", raw, got, err)
		}
	}
	got, err := ParseTests(`[{"name": "unit", "run": "go test ./..."}]`)
	if err != nil || len(got) != 1 || got[0].Phase != PreBuild {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := ParseTests(`[{"name": "unit"}]`); err == nil || !strings.Contains(err.Error(), "set run") {
		t.Errorf("invalid: %v", err)
	}
	if _, err := ParseTests(`[{"name": "unit", "run": "x", "dir": "a"}]`); err == nil || !strings.Contains(err.Error(), `unknown field "dir"`) {
		t.Errorf("unknown field: err = %v", err)
	}
	if _, err := ParseTests(`[`); err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Errorf("not JSON: %v", err)
	}
}

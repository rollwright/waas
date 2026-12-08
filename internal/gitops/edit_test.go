package gitops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = "testdata/environment/staging/backend.yaml"

func load(t *testing.T) (*Doc, []byte) {
	t.Helper()
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return doc, raw
}

// changed are the lines that differ between before and after, as "-old"
// and "+new", in order. The edits keep the line count or add lines, so a
// line-by-line walk with insertions is enough.
func changed(before, after []byte) []string {
	a, b := strings.Split(string(before), "\n"), strings.Split(string(after), "\n")
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i++
			j++
		case j < len(b) && len(b)-j > len(a)-i:
			out = append(out, "+"+b[j])
			j++
		default:
			if i < len(a) {
				out = append(out, "-"+a[i])
				i++
			}
			if j < len(b) {
				out = append(out, "+"+b[j])
				j++
			}
		}
	}
	return out
}

func path(dotted string) Path { return Path(strings.Split(dotted, ".")) }

func TestSet_OnlyTheValueChanges(t *testing.T) {
	for name, tc := range map[string]struct {
		at, value string
		want      []string
	}{
		"plain": {"services.accounts-staging.tag", "build-42-sha-1234567", []string{
			"-    tag: build-41-sha-180c645", "+    tag: build-42-sha-1234567"}},
		"double-quoted, comment kept": {"services.billing-staging.tag", "build-8-sha-bbbbbbb", []string{
			`-    tag: "build-7-sha-aaaaaaa"   # quoted, with a comment after`,
			`+    tag: "build-8-sha-bbbbbbb"   # quoted, with a comment after`}},
		"single-quoted, nested": {"services.billing-staging.image.tag", "build-8-sha-bbbbbbb", []string{
			"-      tag: 'build-7-sha-aaaaaaa'", "+      tag: 'build-8-sha-bbbbbbb'"}},
		"plain needs quotes": {"services.accounts-staging.tag", "1.10", []string{
			"-    tag: build-41-sha-180c645", `+    tag: "1.10"`}},
		"inline comment kept": {"services.accounts-staging.port", "9090", []string{
			"-    port: 8080 # the image listens on plain HTTP; TLS ends at the ingress",
			`+    port: "9090" # the image listens on plain HTTP; TLS ends at the ingress`}},
		"inside an inline map": {"services.ledger-staging.resources.requests.cpu", "200m", []string{
			"-    resources: {requests: {cpu: 100m}}", "+    resources: {requests: {cpu: 200m}}"}},
		"inline map, flow characters quoted": {"services.ledger-staging.resources.requests.cpu", "a,b", []string{
			"-    resources: {requests: {cpu: 100m}}", `+    resources: {requests: {cpu: "a,b"}}`}},
		"missing field added first": {"services.ledger-staging.tag", "build-1-sha-ccccccc", []string{
			"+    tag: build-1-sha-ccccccc"}},
		"missing mapping added": {"services.ledger-staging.image.digest", "sha256:" + strings.Repeat("a", 64), []string{
			"+    image:", "+      digest: sha256:" + strings.Repeat("a", 64)}},
	} {
		t.Run(name, func(t *testing.T) {
			doc, raw := load(t)
			if err := doc.Set(path(tc.at), tc.value); err != nil {
				t.Fatal(err)
			}
			got := changed(raw, doc.Bytes())
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("diff:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			if v, ok, err := doc.Get(path(tc.at)); err != nil || !ok || v != tc.value {
				t.Errorf("read back %q, %v, %v", v, ok, err)
			}
		})
	}
}

func TestSet_Refused(t *testing.T) {
	for name, tc := range map[string]struct{ at, want string }{
		"under an anchor":     {"services.accounts-staging.probes.readiness.path", `anchor "fastProbes"`},
		"through an alias":    {"services.billing-staging.probes.readiness.path", "anchor"},
		"a mapping":           {"services.billing-staging.image", "holds a mapping"},
		"under an inline map": {"services.notify-staging.tag", "written inline"},
		"under a value":       {"services.accounts-staging.tag.inner", "goes under is a value"},
		"a list item key":     {"services.accounts-staging.hosts.x", "goes under is a list"},
	} {
		t.Run(name, func(t *testing.T) {
			doc, raw := load(t)
			err := doc.Set(path(tc.at), "x")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
			if string(doc.Bytes()) != string(raw) {
				t.Error("a refused edit changed the file")
			}
		})
	}
}

func TestParsePath(t *testing.T) {
	p, err := ParsePath(`."services"."api-staging"."tag"`)
	if err != nil || p.Dotted() != "services.api-staging.tag" || p.String() != `."services"."api-staging"."tag"` {
		t.Errorf("%v, %v", p, err)
	}
	for _, bad := range []string{"", "services.api", `."a b"`, `."a".`, `.a`, `."a"|del(.)`} {
		if _, err := ParsePath(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestFind(t *testing.T) {
	dir := "testdata"
	got, err := Find(dir, "environment/staging", path("services.accounts-staging"))
	if err != nil || got != "environment/staging/backend.yaml" {
		t.Errorf("directory: %q, %v", got, err)
	}
	if got, err := Find(dir, "environment/staging/backend.yaml", path("services.billing-staging")); err != nil || got != "environment/staging/backend.yaml" {
		t.Errorf("file: %q, %v", got, err)
	}
	_, err = Find(dir, "environment/staging", path("services.nope"))
	if nf, ok := err.(*NotFound); !ok || len(nf.Matches) != 0 || !strings.Contains(err.Error(), "found 0: none") {
		t.Errorf("missing: %v", err)
	}

	// Two files holding the service is an error, not a guess.
	two := t.TempDir()
	for _, f := range []string{"a.yaml", "b.yml"} {
		writeFile(t, filepath.Join(two, "env", f), "services:\n  api:\n    tag: x\n")
	}
	writeFile(t, filepath.Join(two, "env", "notes.txt"), "services:\n  api: {}\n")
	_, err = Find(two, "env", path("services.api"))
	if nf, ok := err.(*NotFound); !ok || strings.Join(nf.Matches, ",") != "env/a.yaml,env/b.yml" {
		t.Errorf("two: %v", err)
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

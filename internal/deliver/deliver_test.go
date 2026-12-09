package deliver

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/sign"
)

const (
	reg    = "reg.example/p"
	commit = "cccccccccccccccccccccccccccccccccccccccc"
	tag    = "build-9-sha-ccccccc"
	digest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
)

// fakes records what a delivery did, and fails where told.
type fakes struct {
	log       []string
	pushErr   error
	canPush   error
	signErr   error
	verifyErr error
	testErr   error
	changed   int // files differing, for promotion
	images    map[string]string
	// checkPush fails CheckPush; checked are the repositories it checked.
	checkPush error
	checked   []string
}

func (f *fakes) add(s string) { f.log = append(f.log, s) }

func (f *fakes) Commit(_ context.Context, file, msg string) (bool, error) {
	f.add("commit " + msg)
	return true, nil
}
func (f *fakes) Push(_ context.Context, ref string, _ int) error {
	f.add("push " + ref)
	return f.pushErr
}
func (f *fakes) CanPush(context.Context) error { return f.canPush }

func (f *fakes) Digest(_ context.Context, ref string) (string, error) {
	if d, ok := f.images[ref]; ok {
		return d, nil
	}
	return "", errors.New("no " + ref)
}
func (f *fakes) Exists(_ context.Context, ref string) (bool, error) {
	_, ok := f.images[ref]
	return ok, nil
}
func (f *fakes) Copy(_ context.Context, src, dst string) error {
	f.add("copy " + src + " " + dst)
	f.images[dst] = f.images[src]
	return nil
}
func (f *fakes) CheckPush(_ context.Context, repo string) error {
	f.checked = append(f.checked, repo)
	return f.checkPush
}

func (f *fakes) Changed(context.Context, string, string) (int, error) { return f.changed, nil }

type signer struct{ f *fakes }

func (s signer) Sign(_ context.Context, ref string) error { s.f.add("sign " + ref); return s.f.signErr }
func (s signer) Verify(_ context.Context, ref string) error {
	s.f.add("verify " + ref)
	return s.f.verifyErr
}

func (f *fakes) Project(_ context.Context, p build.Project, _ io.Writer) error {
	f.add("project " + p.Type())
	return nil
}
func (f *fakes) Image(_ context.Context, img build.Image, _ io.Writer) error {
	var args []string
	for _, kv := range img.BuildArgs {
		args = append(args, kv[0]+"="+kv[1])
	}
	f.add("image " + img.Ref + " load=" + map[bool]string{true: "yes", false: "no"}[img.Load] + " " + strings.Join(args, ","))
	f.images[img.Ref] = digest
	return nil
}

type builder struct{ f *fakes }

func (b builder) Project(ctx context.Context, p build.Project, out io.Writer) error {
	return b.f.Project(ctx, p, out)
}
func (b builder) Image(ctx context.Context, img build.Image, out io.Writer) error {
	return b.f.Image(ctx, img, out)
}
func (b builder) Push(_ context.Context, img build.Image, _ io.Writer) error {
	b.f.add("push-image " + img.Ref)
	return nil
}

type tester struct{ f *fakes }

func (t tester) Check([]services.Test) error { return nil }
func (t tester) Run(_ context.Context, ts []services.Test, p services.Phase, image string) error {
	t.f.add("test " + string(p) + " " + image)
	return t.f.testErr
}

// setup is a GitOps checkout holding staging's api at stagingTag and
// production's at an old tag, and the request to deliver production.
func setup(t *testing.T, stagingTag string) (Request, Deps, *fakes) {
	t.Helper()
	dir := t.TempDir()
	write := func(env, body string) {
		path := filepath.Join(dir, "environment", env, "backend.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("staging", "services:\n  api-staging:\n    tag: "+stagingTag+"\n")
	write("production", "services:\n  api-production:\n    tag: build-1-sha-aaaaaaa\n")
	f := &fakes{images: map[string]string{reg + "/api-staging:" + stagingTag: digest}}
	target, _ := gitops.DefaultTarget("api-production", "production")
	r := Request{
		Service: "api-production", Environment: "production", Target: target,
		Repository: reg + "/api-production", Tag: tag, Commit: commit,
		Project: build.Nx{Settings: build.Settings{NxProject: "api"}},
		Image:   build.Image{Dockerfile: "Dockerfile", BuildArgs: [][2]string{{"NX_PROJECT", "other"}}},
		GitRef:  "main", Attempts: 1,
	}
	d := Deps{GitOpsDir: dir, Git: f, Registry: f, Compare: f, Signer: sign.None{}, Verifier: sign.None{},
		Builder: builder{f}, Tests: tester{f}}
	return r, d, f
}

func values(t *testing.T, d Deps) string {
	raw, _ := os.ReadFile(filepath.Join(d.GitOpsDir, "environment", "production", "backend.yaml"))
	return string(raw)
}

func TestBuilt(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Tests = []services.Test{{Name: "u", Run: "true", Phase: services.PreBuild}, {Name: "s", Run: "true", Phase: services.PostBuild}}
	d.Signer = signer{f}
	res, err := Run(context.Background(), r, d)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"test pre_build ",
		"project nx",
		"image " + reg + "/api-production:" + tag + " load=yes NX_PROJECT=other",
		"test post_build " + reg + "/api-production:" + tag,
		"push-image " + reg + "/api-production:" + tag,
		"sign " + reg + "/api-production@" + digest,
		"commit production: Update api-production to " + tag,
		"push main",
	}
	if strings.Join(f.log, "\n") != strings.Join(want, "\n") {
		t.Errorf("did:\n%s\nwant:\n%s", strings.Join(f.log, "\n"), strings.Join(want, "\n"))
	}
	if res.Outcome != Built || res.How != "built and signed" || res.Image.Digest != digest || !strings.Contains(values(t, d), "tag: "+tag) {
		t.Errorf("result %+v\n%s", res, values(t, d))
	}
}

func TestUnchangedAndDecide(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Until = UntilDecide
	res, err := Run(context.Background(), r, d)
	if err != nil || res.Outcome != BuildNeeded || len(f.log) != 0 {
		t.Errorf("decide: %v, %+v, did %v", err, res, f.log)
	}
	r.Tag = "build-1-sha-aaaaaaa" // what production holds
	r.Until = ""
	res, err = Run(context.Background(), r, d)
	if err != nil || res.Outcome != Unchanged || len(f.log) != 0 {
		t.Errorf("re-run: %v, %+v, did %v", err, res, f.log)
	}
}

func TestPromoted(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
	r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
	d.Signer, d.Verifier = signer{f}, signer{f}
	res, err := Run(context.Background(), r, d)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"verify " + reg + "/api-staging@" + digest,
		"copy " + reg + "/api-staging:build-5-sha-bbbbbbb " + reg + "/api-production:build-5-sha-bbbbbbb",
		"sign " + reg + "/api-production@" + digest,
		"commit production: Update api-production to build-5-sha-bbbbbbb",
		"push main",
	}
	if strings.Join(f.log, "\n") != strings.Join(want, "\n") {
		t.Errorf("did:\n%s", strings.Join(f.log, "\n"))
	}
	if res.Outcome != Promoted || res.How != "promoted from staging and signed" {
		t.Errorf("result %+v", res)
	}

	// Run again: the values hold it, nothing is copied or signed.
	f.log = nil
	res, err = Run(context.Background(), r, d)
	if err != nil || res.Outcome != Unchanged || len(f.log) != 0 {
		t.Errorf("re-run: %v, %+v, did %v", err, res, f.log)
	}
}

func TestPromotion_FallsBackToBuild(t *testing.T) {
	for name, tc := range map[string]func(*fakes){
		"code differs":    func(f *fakes) { f.changed = 2 },
		"bad signature":   func(f *fakes) { f.verifyErr = errors.New("no signatures") },
		"copy not signed": func(f *fakes) { f.signErr = errors.New("kms") },
	} {
		r, d, f := setup(t, "build-5-sha-bbbbbbb")
		r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
		r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
		d.Verifier = signer{f}
		if name == "copy not signed" {
			d.Signer = signer{f}
		}
		tc(f)
		r.Until = UntilDecide
		res, err := Run(context.Background(), r, d)
		if err != nil || res.Outcome != BuildNeeded || !strings.Contains(res.Reason, "building") {
			t.Errorf("%s: %v, %+v", name, err, res)
		}
	}
	// No source values: builds too.
	r, d, _ := setup(t, "x")
	r.Promote = &Source{Service: "web-staging", Environment: "staging"}
	r.Promote.Target, _ = gitops.DefaultTarget("web-staging", "staging")
	r.Until = UntilDecide
	if res, err := Run(context.Background(), r, d); err != nil || res.Outcome != BuildNeeded {
		t.Errorf("no source: %v, %+v", err, res)
	}
}

func TestFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		set     func(*fakes, *Deps)
		want    string
		pushed  bool
		written bool
	}{
		"sign failure":    {func(f *fakes, d *Deps) { d.Signer = signer{f}; f.signErr = errors.New("kms down") }, "kms down", true, false},
		"push conflict":   {func(f *fakes, d *Deps) { f.pushErr = errors.New("rebasing on origin/main") }, "rebasing", true, true},
		"preflight":       {func(f *fakes, d *Deps) { f.canPush = errors.New("403") }, "preflight", false, false},
		"post_build test": {func(f *fakes, d *Deps) { f.testErr = errors.New("smoke failed") }, "not pushed", false, false},
	} {
		r, d, f := setup(t, "x")
		r.Tests = []services.Test{{Name: "s", Run: "true", Phase: services.PostBuild}}
		tc.set(f, &d)
		_, err := Run(context.Background(), r, d)
		log := strings.Join(f.log, "\n")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(log, "push-image") != tc.pushed || strings.Contains(log, "commit ") != tc.written {
			t.Errorf("%s: did\n%s", name, log)
		}
	}
}

func TestSummary(t *testing.T) {
	s := Summary(Row{Service: "api", Environment: "staging", Image: "x:1", Commit: commit, Result: "built",
		File: "environment/staging/backend.yaml", DashboardURL: "https://argo/{environment}-{app}"})
	if !strings.Contains(s, "`ccccccc`") || !strings.Contains(s, "(https://argo/staging-backend)") {
		t.Errorf("summary:\n%s", s)
	}
}

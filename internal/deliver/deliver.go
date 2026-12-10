// Package deliver delivers one service, start to finish, in this order:
//
//  0. the plan: with an online plan's decision (Planned), the delivery first
//     decides again, only reading, and stops when it differs: the plan is
//     stale, and is made again rather than guessed past;
//  1. promote: the image the environment before runs, when it was built
//     from the code being delivered (verified, copied, signed, written);
//  2. confirm: the values already hold this run's image, so a re-run
//     stops here;
//  3. preflight: the registry takes the image and the GitOps repository
//     the tag, before anything is built, unless the plan checked it;
//  4. the pre_build tests, then the project build;
//  5. the image build, its post_build tests, then the push;
//  6. sign it, then write it to the GitOps repository.
//
// Every outside system is an interface in Deps, so the tests run each path
// on fakes. A promotion that can't complete builds instead, as it did
// before; any other failure is the delivery's.
package deliver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/promote"
	"github.com/rollwright/waas/internal/registry"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/sign"
	"github.com/rollwright/waas/internal/source"
	"github.com/rollwright/waas/internal/tests"
)

// Outcome is how a delivery ended.
type Outcome string

// Recorded says a delivery that ended so is recorded: one that changed
// something or failed, not one that found the image there already or
// stopped before the build as asked.
func (o Outcome) Recorded() bool { return o != Unchanged && o != BuildNeeded }

const (
	// Unchanged: the values held this run's image already.
	Unchanged Outcome = "unchanged"
	// Promoted: the source environment's image was promoted.
	Promoted Outcome = "promoted"
	// Built: the image was built, pushed and written.
	Built Outcome = "built"
	// BuildNeeded: the delivery stopped before the build, as asked (Until).
	BuildNeeded Outcome = "build-needed"
)

// UntilDecide stops a delivery once it knows a build is needed: what is left
// needs the toolchain.
const UntilDecide = "decide"

// Request is what to deliver.
type Request struct {
	// Service is the service's values key, such as api-staging.
	Service     string
	Environment string
	// Target is where its image is written in the GitOps repository.
	Target gitops.Target
	// Repository is its image without a tag, registry/name.
	Repository string
	// Tag is this run's image tag.
	Tag string
	// Commit is the commit delivered.
	Commit string
	// Promote, set, is the environment whose image may be promoted.
	Promote *Source
	// Tests are the service's tests, every phase.
	Tests []services.Test
	// Project is the project build; build.None for none.
	Project build.Project
	// Image is the image build: its Dockerfile, target, the build
	// arguments the caller adds (over the project's) and secrets.
	Image build.Image
	// GitRef is the GitOps branch; Attempts how often a push is tried.
	GitRef   string
	Attempts int
	// Until, UntilDecide, stops once a build is known to be needed.
	Until string
	// Preflighted says the plan checked the pushes already (an online
	// plan's "preflight"): the preflight is skipped.
	Preflighted bool
	// Planned, set, is what an online plan decided for the service: the
	// deliver does that, or fails when the plan is stale.
	Planned *services.Change
}

// Source is the environment an image is promoted from.
type Source struct {
	Service     string
	Environment string
	Target      gitops.Target
	// Repository is its image without a tag, when its values don't say.
	Repository string
}

// Git is the GitOps checkout's git.
type Git interface {
	Commit(ctx context.Context, file, message string) (changed bool, err error)
	Push(ctx context.Context, ref string, attempts int) error
	CanPush(ctx context.Context) error
}

var (
	_ Git     = gitops.Git{}
	_ Builder = build.Docker{}
)

// Builder builds the project and the image.
type Builder interface {
	Project(ctx context.Context, p build.Project, out io.Writer) error
	// Image builds img, and pushes it unless img.Load.
	Image(ctx context.Context, img build.Image, out io.Writer) error
	Push(ctx context.Context, img build.Image, out io.Writer) error
}

// Tester runs the service's tests.
type Tester interface {
	// Check checks every path the tests name, before any runs.
	Check(all []services.Test) error
	// Run runs one phase's tests; image is the built image, or "".
	Run(ctx context.Context, phase []services.Test, p services.Phase, image string) error
}

// Deps are the systems a delivery uses.
type Deps struct {
	// GitOpsDir is the GitOps checkout; Git its git.
	GitOpsDir string
	Git       Git
	Registry  registry.Registry
	// Compare compares commits, for promotion.
	Compare  source.Compare
	Signer   sign.Signer
	Verifier sign.Verifier
	Builder  Builder
	Tests    Tester
	// Out gets the log.
	Out io.Writer
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Result is how a delivery went.
type Result struct {
	Outcome Outcome
	// Image is what the values hold now; Shown it as the target writes it.
	Image gitops.Image
	Shown string
	// File is the values file, in the GitOps repository.
	File string
	// How is how the image got there: built, built and signed, promoted
	// from staging, or unchanged.
	How string
	// Reason is why a promotion didn't happen, when one was asked.
	Reason   string
	Duration time.Duration
}

// Run delivers r. The Result says how far it got, failing too.
func Run(ctx context.Context, r Request, d Deps) (res Result, err error) {
	now := d.Now
	if now == nil {
		now = time.Now
	}
	out := d.Out
	if out == nil {
		out = io.Discard
	}
	start := now()
	defer func() { res.Duration = now().Sub(start) }()

	p, file, doc, err := gitops.Open(d.GitOpsDir, r.Target)
	res.File = file
	if err != nil {
		return res, err
	}
	img := gitops.Image{Tag: r.Tag, Repository: r.Repository}
	res.Image, res.Shown = img, img.Shown(p)

	if r.Planned != nil {
		if err := followsPlan(ctx, r, d); err != nil {
			return res, err
		}
		fmt.Fprintln(out, "✅ Plan:", r.Planned)
	}

	if r.Promote != nil {
		promoted, reason, err := promoteFrom(ctx, r, d, doc, p, out)
		if err != nil {
			return res, err
		}
		if promoted != nil {
			res.Image, res.Shown = *promoted, promoted.Shown(p)
			if promoted.Digest == "" { // the values hold it already
				res.Outcome, res.How = Unchanged, "unchanged, the tag is already set"
				fmt.Fprintf(out, "✅ %s already holds %s\n", file, res.Shown)
				return res, nil
			}
			res.Outcome, res.How = Promoted, "promoted from "+r.Promote.Environment
			if !off(d.Signer) {
				res.How += " and signed"
			}
			return res, land(ctx, r, d, file, doc, p, *promoted)
		}
		res.Reason = reason
		fmt.Fprintln(out, "ℹ️", reason)
	}

	same, err := gitops.Holds(doc, p, img)
	if err != nil {
		return res, fmt.Errorf("%s: %w", file, err)
	}
	if same {
		res.Outcome, res.How = Unchanged, "unchanged, the tag is already set"
		fmt.Fprintf(out, "✅ %s already holds %s\n", file, res.Shown)
		return res, nil
	}
	if r.Until == UntilDecide {
		res.Outcome = BuildNeeded
		fmt.Fprintln(out, "ℹ️ A build is needed")
		return res, nil
	}

	if r.Preflighted {
		fmt.Fprintln(out, "✅ Preflight: checked by the plan")
	} else {
		if err := errors.Join(d.Registry.CheckPush(ctx, r.Repository), d.Git.CanPush(ctx)); err != nil {
			return res, fmt.Errorf("preflight: %w", err)
		}
		fmt.Fprintln(out, "✅ Preflight: the registry and the GitOps repository take pushes")
	}

	if err := d.Tests.Check(r.Tests); err != nil {
		return res, err
	}
	if pre := tests.Of(r.Tests, services.PreBuild); len(pre) > 0 {
		if err := d.Tests.Run(ctx, pre, services.PreBuild, ""); err != nil {
			return res, err
		}
	}
	if err := d.Builder.Project(ctx, r.Project, out); err != nil {
		return res, err
	}

	im := r.Image
	im.Ref = img.Ref()
	added := im.BuildArgs
	im.BuildArgs = nil
	im = im.WithBuildArgs(r.Project.BuildArgs()).WithBuildArgs(added)
	post := tests.Of(r.Tests, services.PostBuild)
	im.Load = len(post) > 0
	if err := d.Builder.Image(ctx, im, out); err != nil {
		return res, err
	}
	if im.Load {
		if err := d.Tests.Run(ctx, post, services.PostBuild, im.Ref); err != nil {
			return res, fmt.Errorf("%s not pushed: %w", im.Ref, err)
		}
		if err := d.Builder.Push(ctx, im, out); err != nil {
			return res, err
		}
	}
	fmt.Fprintln(out, "✅ Built and pushed", im.Ref)

	res.How = "built"
	if img.Digest, err = d.Registry.Digest(ctx, im.Ref); err != nil {
		return res, err
	}
	if !off(d.Signer) {
		ref, err := sign.ByDigest(im.Ref, img.Digest)
		if err != nil {
			return res, err
		}
		if err := d.Signer.Sign(ctx, ref); err != nil {
			return res, fmt.Errorf("signing %s: %w", ref, err)
		}
		fmt.Fprintln(out, "✅ Signed", ref)
		res.How = "built and signed"
	}
	res.Image, res.Shown = img, img.Shown(p)
	res.Outcome = Built
	return res, land(ctx, r, d, file, doc, p, img)
}

// followsPlan says whether r's delivery still does what the plan decided:
// decided again, only reading, the action and the images match. Else the
// plan is stale: the values or the environment before changed since.
func followsPlan(ctx context.Context, r Request, d Deps) error {
	now, err := Preview(ctx, r, d)
	if err != nil {
		return err
	}
	planned := *r.Planned
	if now.Action == planned.Action && now.Current == planned.Current && now.Next == planned.Next {
		return nil
	}
	return fmt.Errorf("the plan is stale for %s: it planned %s, and now it would %s: plan again", r.Service, planned, now.Change)
}

// promoteFrom is the image promoted from r.Promote, or nil with the reason
// it builds instead; without a digest, the values (doc, at p) hold it
// already and nothing was done. Nothing here fails the delivery: what can't
// be promoted is built.
func promoteFrom(ctx context.Context, r Request, d Deps, doc *gitops.Doc, p gitops.Paths, out io.Writer) (*gitops.Image, string, error) {
	from, reason := promotable(ctx, r, d)
	if from == nil {
		return nil, reason, nil
	}
	fmt.Fprintln(out, "ℹ️", reason)
	to := gitops.Image{Tag: from.Tag, Repository: r.Repository}
	if same, err := gitops.Holds(doc, p, to); err == nil && same {
		return &to, "", nil
	}
	srcRef := from.Repository + ":" + from.Tag
	digest, err := d.Registry.Digest(ctx, srcRef)
	if err != nil {
		return nil, fmt.Sprintf("not promoting %s: %v: building", srcRef, err), nil
	}
	if !off(d.Verifier) {
		ref, err := sign.ByDigest(srcRef, digest)
		if err == nil {
			err = d.Verifier.Verify(ctx, ref)
		}
		if err != nil {
			return nil, fmt.Sprintf("not promoting %s: no valid signature: building it again, signed", srcRef), nil
		}
	}
	to.Digest = digest
	if err := d.Registry.Copy(ctx, srcRef, to.Ref()); err != nil {
		return nil, fmt.Sprintf("not promoting: copying %s: %v: building", srcRef, err), nil
	}
	fmt.Fprintf(out, "✅ Copied %s to %s\n", srcRef, to.Ref())
	if !off(d.Signer) {
		ref, _ := sign.ByDigest(to.Ref(), digest)
		if err := d.Signer.Sign(ctx, ref); err != nil {
			return nil, fmt.Sprintf("not promoting: signing %s: %v: building", ref, err), nil
		}
	}
	return &to, "", nil
}

// promotable is the image r.Promote's environment runs when it was built
// from r.Commit, with why; else nil, with why not. It only reads: the source
// values and the commits.
func promotable(ctx context.Context, r Request, d Deps) (*gitops.Image, string) {
	src := r.Promote
	sp, file, sdoc, err := gitops.Open(d.GitOpsDir, src.Target)
	if err != nil {
		return nil, fmt.Sprintf("not promoting from %s: %v: building", src.Environment, err)
	}
	from, err := gitops.Read(sdoc, sp)
	if err != nil {
		return nil, fmt.Sprintf("not promoting: %s: %v: building", file, err)
	}
	if from.Repository == "" {
		from.Repository = src.Repository
	}
	dec := promote.Decide(ctx, from.Repository, from.Tag, r.Commit, d.Compare)
	if !dec.Promote {
		return nil, dec.Reason
	}
	return &from, dec.Reason
}

// land writes img into the values file, then commits and pushes it.
func land(ctx context.Context, r Request, d Deps, file string, doc *gitops.Doc, p gitops.Paths, img gitops.Image) error {
	if err := gitops.Write(doc, p, img); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if err := os.WriteFile(filepath.Join(d.GitOpsDir, file), doc.Bytes(), 0o644); err != nil {
		return err
	}
	msg := fmt.Sprintf("%s: Update %s to %s", r.Environment, r.Service, img.Tag)
	changed, err := d.Git.Commit(ctx, file, msg)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	if err := d.Git.Push(ctx, r.GitRef, r.Attempts); err != nil {
		return fmt.Errorf("writing %s to %s: %w", img.Tag, file, err)
	}
	return nil
}

// off reports whether s signs or verifies nothing: nil or sign.None.
func off(s any) bool {
	if s == nil {
		return true
	}
	_, none := s.(sign.None)
	return none
}

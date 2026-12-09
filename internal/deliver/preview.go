package deliver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/services"
)

// Change is what a delivery would do, found without doing it, and the values
// file it reads.
type Change struct {
	services.Change
	// File is the values file, in the GitOps repository.
	File string
}

// Preview is what Run would do with r, decided the way Run decides it but
// only reading: the values, the source environment's values and the
// commits. A promotion previewed may still build, when its image can't be
// copied or verified.
func Preview(ctx context.Context, r Request, d Deps) (Change, error) {
	p, file, doc, err := gitops.Open(d.GitOpsDir, r.Target)
	c := Change{File: file}
	if err != nil {
		return c, err
	}
	shown := p
	shown.Digest = nil // not known before it's built or copied
	if cur, err := gitops.Read(doc, p); err == nil && (cur.Tag != "" || cur.Repository != "") {
		c.Current = cur.Shown(shown)
	}
	if r.Promote != nil {
		from, reason := promotable(ctx, r, d)
		c.Reason = reason
		if from != nil {
			to := gitops.Image{Tag: from.Tag, Repository: r.Repository}
			c.Action, c.Next = services.Promote, to.Shown(shown)
			if same, err := gitops.Holds(doc, p, to); err == nil && same {
				c.Action = services.Unchanged
			}
			return c, nil
		}
	}
	img := gitops.Image{Tag: r.Tag, Repository: r.Repository}
	c.Action, c.Next = services.Build, img.Shown(shown)
	same, err := gitops.Holds(doc, p, img)
	if err != nil {
		return c, fmt.Errorf("%s: %w", file, err)
	}
	if same {
		c.Action = services.Unchanged
	}
	return c, nil
}

// Tag is a run's image tag: build-<run>-sha-<the commit's first 7>.
func Tag(run, commit string) (string, error) {
	if run == "" || len(commit) < 7 {
		return "", errors.New("no run number or commit to make the tag from: give --tag")
	}
	return "build-" + run + "-sha-" + commit[:7], nil
}

// Online is what an online plan reaches to decide and check its services.
type Online struct {
	// Registry is where images go, registry/path: a service's image is
	// <registry>/<delivery name>.
	Registry string
	// Tag is this run's image tag; Commit the commit delivered.
	Tag, Commit string
	// Deps are the GitOps checkout and its git, the registry, and the
	// commit comparison promotion decides with.
	Deps Deps
}

// PlanOnline decides what each of p's services will do and, for those that
// change, checks their pushes: the registry for each image, the GitOps
// repository once. It writes each decision into p.Services ("action",
// "current", "next", "reason", then "preflight" once every check passed);
// every check runs, and a failure fails the plan, listing them all.
func PlanOnline(ctx context.Context, p *services.Plan, o Online) error {
	p.Online, p.Tag = true, o.Tag
	if !p.Deliver {
		return nil
	}
	var errs []error
	var changing []services.Entry
	for _, e := range p.Services {
		r, err := requestFor(p, e, o)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		c, err := Preview(ctx, r, o.Deps)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		e.SetChange(c.Change)
		if c.Action == services.Unchanged {
			continue
		}
		changing = append(changing, e)
		if err := o.Deps.Registry.CheckPush(ctx, r.Repository); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
		}
	}
	if len(changing) > 0 {
		if err := o.Deps.Git.CanPush(ctx); err != nil {
			errs = append(errs, fmt.Errorf("the GitOps repository: %w", err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	for _, e := range changing {
		e.SetPreflighted()
	}
	return nil
}

// requestFor is what delivering e would ask, as far as deciding it needs:
// its values key, where it's written, its image, and where it promotes from.
func requestFor(p *services.Plan, e services.Entry, o Online) (Request, error) {
	name := e.DeliveryName()
	to, err := e.GitOps()
	if err != nil {
		return Request{}, fmt.Errorf("%s: gitops: %w", e.Name(), err)
	}
	registry := strings.TrimSuffix(o.Registry, "/")
	r := Request{Service: name, Environment: p.Name, Target: to, Repository: registry + "/" + name, Tag: o.Tag, Commit: o.Commit}
	if from := p.PromoteFrom; from != nil && e.Promotes() {
		src, err := e.GitOpsFrom()
		if err != nil {
			return Request{}, fmt.Errorf("%s: gitops_from: %w", e.Name(), err)
		}
		fromName := e.DeliveryNameFrom()
		r.Promote = &Source{Service: fromName, Environment: from.Name, Target: src, Repository: registry + "/" + fromName}
	}
	return r, nil
}

// Package deploy is waas deploy: one service, start to finish.
package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	clibuild "github.com/rollwright/waas/cmd/cli/build"
	"github.com/rollwright/waas/cmd/cli/promote"
	"github.com/rollwright/waas/cmd/cli/test"
	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/ci"
	dep "github.com/rollwright/waas/internal/deploy"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/notify"
	"github.com/rollwright/waas/internal/registry"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/sign"
	"github.com/rollwright/waas/internal/tests"
)

// flags are waas deploy's settings.
type flags struct {
	r                                 dep.Request
	project                           clibuild.Flags
	target, registry, testList, jig   string
	repo, host, dir, user             string
	author                            gitops.Author
	fromService, fromEnv, fromTarget  string
	compare                           string
	buildArgs                         []string
	signKey, identity, issuer, ghRepo string
	keyless, insecure                 bool
	dashboardURL                      string
	result                            string
	plan, entry                       string
	serviceType                       string
	preflight                         bool
	planned                           string
}

// Command is waas deploy. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	var f flags
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "deploy one service: promote or build, sign, and write it to the GitOps repository",
		Long: `Deploys one service, in this order:

  1. promote the image --promote-from-environment runs, when it was built
     from the code being deployed: verified, copied, signed, written
  2. stop when the values already hold this run's image (a re-run)
  3. preflight: the registry and the GitOps repository take pushes, unless
     the plan checked it (--preflight=false)
  4. the pre_build tests, then the project build (--type)
  5. the image build, its post_build tests, the push
  6. sign it, then write it to the GitOps repository

--plan and --entry take the service from a plan file (waas plan's output):
its values key, environment, build configuration, project, GitOps target,
tests, promotion and signing; a flag given wins. Any CI deploys a plan this
way, one service per call.

A promotion that can't complete builds instead. --until decide stops before
step 3, once a build is known to be needed: what is left needs the
toolchain. The GitOps repository is cloned from --gitops-repo with
$GIT_TOKEN, or --gitops-dir is a checkout of it.

Outputs outcome (unchanged, promoted, built or build-needed), status
(success or failure), duration in seconds, image-tag, image and file;
--result writes the service, environment, outcome, status, image, tag and
duration to a file as well, failing too, for waas notify --results and waas
metrics record --result.`,
		Example: `  waas deploy --service api-staging --environment staging --gitops-repo acme/gitops \
    --type nx --nx-project api --dockerfile Dockerfile
  waas plan -f services/services.yaml --repository shop > plan.json
  waas deploy --plan plan.json --entry api --gitops-repo acme/gitops`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := getCI()
			res, err := run(cmd, c, &f)
			status := "success"
			if err != nil {
				status = "failure"
			}
			outs := [][2]string{
				{"outcome", string(res.Outcome)},
				{"status", status},
				{"duration", strconv.Itoa(int(res.Duration.Seconds()))},
				{"needs-build", strconv.FormatBool(res.Outcome == dep.BuildNeeded)},
				{"no-changes", strconv.FormatBool(res.Outcome == dep.Unchanged)},
				{"promoted", strconv.FormatBool(res.Outcome == dep.Promoted)},
				{"image-tag", res.Image.Tag},
				{"image", res.Shown},
				{"file", res.File},
			}
			if oerr := c.Output(outs...); oerr != nil {
				err = errors.Join(err, oerr)
			}
			if f.result != "" {
				r := notify.Result{Service: f.r.Service, Environment: f.r.Environment, Outcome: string(res.Outcome), Status: status,
					Image: res.Shown, Tag: f.r.Tag, Duration: int(res.Duration.Seconds()), ServiceType: f.serviceType}
				if werr := r.Write(f.result); werr != nil {
					err = errors.Join(err, werr)
				}
			}
			if err != nil {
				return clibuild.Failure(c, "Deploy of "+f.r.Service, err)
			}
			if res.Outcome == dep.BuildNeeded {
				return nil
			}
			return c.Summary(dep.Summary(dep.Row{Service: f.r.Service, Environment: f.r.Environment, Image: res.Shown,
				Commit: f.r.Commit, Result: res.How, File: res.File, DashboardURL: f.dashboardURL}))
		},
	}
	f.bind(cmd)
	return cmd
}

func (f *flags) bind(cmd *cobra.Command) {
	f.project.Bind(cmd.Flags())
	fs := cmd.Flags()
	fs.StringVar(&f.r.Service, "service", "", "the service's values key, such as api-staging; also its image's name")
	fs.StringVar(&f.target, "gitops", "", `where the image is written, as JSON, the "gitops" waas plan gives the service (default: the tag at services.<service>.tag under environment/<environment>)`)
	fs.StringVar(&f.registry, "registry", env.Get(env.ArtifactRegistry, ""), "where images go, registry/path: the image is <registry>/<service> (default: $ARTIFACT_REGISTRY)")
	fs.StringVar(&f.r.Tag, "tag", "", "this run's image tag (default: build-<run>-sha-<commit>)")
	fs.StringVar(&f.r.Commit, "commit", "", "the commit deployed (default: the CI's)")
	fs.StringVar(&f.repo, "gitops-repo", "", "the GitOps repository to clone: owner/name, or a git URL or path; $GIT_TOKEN signs in")
	fs.StringVar(&f.host, "gitops-host", "github.com", "the host of an owner/name --gitops-repo")
	fs.StringVar(&f.dir, "gitops-dir", "", "a checkout of the GitOps repository, instead of cloning one")
	fs.StringVar(&f.user, "git-user", "x-access-token", "the user $GIT_TOKEN goes with: x-access-token for GitHub, oauth2 for GitLab")
	fs.StringVar(&f.r.GitRef, "git-ref", "main", "the GitOps branch")
	fs.IntVar(&f.r.Attempts, "attempts", 3, "how many times to try the push")
	fs.StringVar(&f.author.Name, "author-name", "waas", "the GitOps commit's author")
	fs.StringVar(&f.author.Email, "author-email", "waas@users.noreply.github.com", "the GitOps commit author's email")
	fs.StringVar(&f.fromService, "promote-from-service", "", "the service whose image may be promoted, such as api-staging")
	fs.StringVar(&f.fromEnv, "promote-from-environment", "", "the environment it runs in; both set, promotion is on")
	fs.StringVar(&f.fromTarget, "promote-from-gitops", "", `where that image is read, as JSON, the "gitops_from" waas plan gives (default: its default target)`)
	fs.StringVar(&f.compare, "compare", "", "how commits are compared for promotion: github or git (default: github inside GitHub Actions, else git); github reads $WAAS_GITHUB_TOKEN")
	fs.StringVar(&f.testList, "tests", "", `the service's tests as JSON, a plan entry's "tests"`)
	fs.StringVar(&f.jig, "jig", "jig", "the jig binary, for jig tests")
	fs.StringVarP(&f.r.Image.Dockerfile, "dockerfile", "d", "Dockerfile", "the Dockerfile")
	fs.StringVar(&f.r.Image.Context, "context", ".", "the build context")
	fs.StringVar(&f.r.Image.Target, "docker-target", "", "the Dockerfile stage to build (default: the last)")
	fs.StringArrayVar(&f.buildArgs, "build-arg", nil, "a build argument, KEY=VALUE, over the type's; repeat for more")
	fs.StringArrayVar(&f.r.Image.Secrets, "secret", nil, "a build secret, id=<name>,env=<variable> or id=<name>,src=<file>; repeat for more")
	fs.StringVar(&f.signKey, "signing-key", "", "sign with this cosign key reference")
	fs.BoolVar(&f.keyless, "signing-keyless", false, "sign keyless, with the CI's OIDC identity")
	fs.StringVar(&f.identity, "signing-identity", "", "keyless: a regular expression of the identities trusted to have signed a promoted image")
	fs.StringVar(&f.issuer, "signing-issuer", "", "keyless: their OIDC issuer")
	fs.StringVar(&f.ghRepo, "signing-github-repository", "", "keyless, in GitHub Actions: the owner/name a promoted image's signer ran in (default: the CI's)")
	fs.StringVar(&f.dashboardURL, "dashboard-url", "", "a link to the deployment for the summary; {environment} and {app} are filled in")
	fs.StringVar(&f.r.Until, "until", "", "decide: stop once a build is known to be needed")
	fs.BoolVar(&f.preflight, "preflight", true, "check the registry and the GitOps repository take pushes before building; false when the plan checked (a plan entry's \"preflight\")")
	fs.StringVar(&f.planned, "planned", "", `what an online plan decided for the service, as JSON: its matrix entry, or any object with its "action", "current" and "next". The deploy does that, or fails when the plan is stale`)
	fs.StringVar(&f.plan, "plan", "", "a plan file, as waas plan prints it: with --entry, it gives every flag not given")
	fs.StringVar(&f.entry, "entry", "", "the service's name in --plan")
	fs.StringVar(&f.serviceType, "service-type", "", "the service's type, for --result's record")
	fs.StringVar(&f.result, "result", "", "write how the deploy ended to this file, as JSON, for waas notify --results")
	fs.BoolVar(&f.insecure, "insecure", false, "allow plain HTTP, for a local registry")
}

// run builds the request and its systems from f, and deploys.
func run(cmd *cobra.Command, c ci.Context, f *flags) (dep.Result, error) {
	ctx, out := cmd.Context(), cmd.OutOrStdout()
	if (f.plan == "") != (f.entry == "") {
		return dep.Result{}, errors.New("deploy: --plan and --entry go together")
	}
	if f.plan != "" {
		if err := fromPlan(cmd.Flags(), f.plan, f.entry); err != nil {
			return dep.Result{}, err
		}
	}
	r := &f.r
	r.Environment = f.project.Environment()
	r.Preflighted = !f.preflight
	if f.planned != "" {
		var c services.Change
		if err := json.Unmarshal([]byte(f.planned), &c); err != nil {
			return dep.Result{}, fmt.Errorf("--planned: %w", err)
		}
		if c.Action != "" {
			r.Planned = &c
		}
	}
	if r.Service == "" || r.Environment == "" {
		return dep.Result{}, errors.New("deploy: --service and --environment are needed")
	}
	if r.Until != "" && r.Until != dep.UntilDecide {
		return dep.Result{}, fmt.Errorf("--until %q: only %s", r.Until, dep.UntilDecide)
	}
	if f.registry == "" {
		return dep.Result{}, errors.New("deploy: --registry, or $ARTIFACT_REGISTRY")
	}
	r.Repository = strings.TrimSuffix(f.registry, "/") + "/" + r.Service
	if r.Commit == "" {
		r.Commit = c.Commit()
	}
	if r.Tag == "" {
		tag, err := dep.Tag(c.Run(), r.Commit)
		if err != nil {
			return dep.Result{}, fmt.Errorf("deploy: %w", err)
		}
		r.Tag = tag
	}
	var err error
	if r.Target, err = target(f.target, r.Service, r.Environment); err != nil {
		return dep.Result{}, err
	}
	if r.Project, err = f.project.Project(); err != nil {
		return dep.Result{}, err
	}
	if r.Tests, err = services.ParseTests(f.testList); err != nil {
		return dep.Result{}, err
	}
	for _, kv := range f.buildArgs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return dep.Result{}, fmt.Errorf("--build-arg %q: KEY=VALUE", kv)
		}
		r.Image.BuildArgs = append(r.Image.BuildArgs, [2]string{k, v})
	}

	d := dep.Deps{Registry: registry.Remote{Insecure: f.insecure}, Builder: build.Docker{}, Out: out,
		Tests: runner{root: f.project.Root(), jig: f.jig, service: r.Service, c: c, out: out}}
	if f.ghRepo == "" {
		f.ghRepo = c.Slug()
	}
	if d.Signer, d.Verifier, err = sign.From(f.signKey, f.keyless, f.identity, f.issuer, f.ghRepo); err != nil {
		return dep.Result{}, err
	}
	if f.fromService != "" && f.fromEnv != "" {
		src := &dep.Source{Service: f.fromService, Environment: f.fromEnv, Repository: strings.TrimSuffix(f.registry, "/") + "/" + f.fromService}
		if src.Target, err = target(f.fromTarget, f.fromService, f.fromEnv); err != nil {
			return dep.Result{}, err
		}
		r.Promote = src
		if d.Compare, err = promote.Comparer(c, f.compare, "", env.Get(env.GitHubToken, ""), ""); err != nil {
			return dep.Result{}, err
		}
	}

	g, done, err := gitops.Checkout(ctx, gitops.Source{Dir: f.dir, Repo: f.repo, Host: f.host, Ref: r.GitRef,
		User: f.user, Token: env.Get(env.GitToken, ""), Author: f.author})
	if err != nil {
		return dep.Result{}, fmt.Errorf("deploy: %w", err)
	}
	defer done()
	d.GitOpsDir, d.Git = g.Dir, g
	return dep.Run(ctx, *r, d)
}

// target is raw, a target as JSON, or for "" the default for service in
// environment.
func target(raw, service, environment string) (gitops.Target, error) {
	if raw == "" || raw == "null" {
		return gitops.DefaultTarget(service, environment)
	}
	var t gitops.Target
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return t, fmt.Errorf("%q is not a target: %w", raw, err)
	}
	return t, nil
}

// runner runs the tests as waas test does, reporting to the CI.
type runner struct {
	root, jig, service string
	c                  ci.Context
	out                io.Writer
}

var _ dep.Tester = runner{}

func (t runner) Check(all []services.Test) error { return tests.Check(t.root, all) }

func (t runner) Run(ctx context.Context, ts []services.Test, p services.Phase, image string) error {
	return test.Run(ctx, t.c, ts, tests.Options{Root: t.root, Phase: p, Service: t.service, Image: image, Jig: t.jig, Out: t.out})
}

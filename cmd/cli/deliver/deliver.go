// Package deliver is waas deliver: one service, start to finish.
package deliver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/ci"
	dl "github.com/rollwright/waas/internal/deliver"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/metrics"
	"github.com/rollwright/waas/internal/notify"
	"github.com/rollwright/waas/internal/registry"
	"github.com/rollwright/waas/internal/secrets"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/sign"
	"github.com/rollwright/waas/internal/source"
	"github.com/rollwright/waas/internal/tests"
)

// flags are waas deliver's settings.
type flags struct {
	r                                 dl.Request
	project                           projectFlags
	secrets                           secrets.From
	promote                           bool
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

// Command is waas deliver. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	var f flags
	cmd := &cobra.Command{
		Use:   "deliver",
		Short: "deliver one service: promote or build, sign, and write it to the GitOps repository",
		Long: `Delivers one service, in this order:

  1. promote the image --promote-from-environment runs, when it was built
     from the code being delivered: verified, copied, signed, written
  2. stop when the values already hold this run's image (a re-run)
  3. preflight: the registry and the GitOps repository take pushes, unless
     the plan checked it (--preflight=false)
  4. the pre_build tests, then the project build (--type)
  5. the image build, its post_build tests, the push
  6. sign it, then write it to the GitOps repository

--plan and --entry take the service from a plan file (waas plan's output):
its values key, environment, build configuration, project, GitOps target,
tests, promotion and signing; a flag given wins. Any CI delivers a plan this
way, one service per call.

A promotion that can't complete builds instead. The project builds in its
toolchain's image, .NET's SDK or Node of the project's version, so only
Docker is needed. The GitOps repository is cloned from --gitops-repo with
$GIT_TOKEN, or --gitops-dir is a checkout of it.

Outputs outcome (unchanged, promoted or built), status
(success or failure), duration in seconds, image-tag, image and file;
--result writes the service, environment, outcome, status, image, tag and
duration to a file as well, failing too, for waas notify --results.

A delivery that changed something or failed records itself where
$WAAS_API_URL (the WaaS UI) or $WAAS_METRICS_URL (an endpoint of your own)
says, signed in with $WAAS_API_KEY or else an OIDC token; with neither set,
nothing is recorded. A record that fails never fails the delivery.`,
		Example: `  waas deliver --service api-staging --environment staging --gitops-repo acme/gitops \
    --type nx --nx-project api --dockerfile Dockerfile
  waas plan -f services/services.yaml --repository shop > plan.json
  waas deliver --plan plan.json --entry api --gitops-repo acme/gitops`,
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
				{"no-changes", strconv.FormatBool(res.Outcome == dl.Unchanged)},
				{"promoted", strconv.FormatBool(res.Outcome == dl.Promoted)},
				{"image-tag", res.Image.Tag},
				{"image", res.Shown},
				{"file", res.File},
			}
			if oerr := c.Output(outs...); oerr != nil {
				err = errors.Join(err, oerr)
			}
			tag := res.Image.Tag
			if tag == "" {
				tag = f.r.Tag
			}
			r := notify.Result{Service: f.r.Service, Environment: f.r.Environment, Outcome: string(res.Outcome), Status: status,
				Image: res.Shown, Tag: tag, Duration: int(res.Duration.Seconds()), ServiceType: f.serviceType}
			if f.result != "" {
				if werr := r.Write(f.result); werr != nil {
					err = errors.Join(err, werr)
				}
			}
			if res.Outcome.Recorded() {
				record(cmd, c, r)
			}
			if err != nil {
				return failure(c, "Deliver of "+f.r.Service, err)
			}
			return c.Summary(dl.Summary(dl.Row{Service: f.r.Service, Environment: f.r.Environment, Image: res.Shown,
				Commit: f.r.Commit, Result: res.How, File: res.File, DashboardURL: f.dashboardURL}))
		},
	}
	f.bind(cmd)
	return cmd
}

// record records the delivery where $WAAS_API_URL or $WAAS_METRICS_URL say,
// when one is set; a record that fails is reported, never failing the
// delivery.
func record(cmd *cobra.Command, c ci.Context, r notify.Result) {
	d := metrics.Delivery{ServiceType: "unknown"}
	metrics.Fill(&d, r, func(string) bool { return false })
	link, recorded, err := metrics.SettingsFromEnv().Record(cmd.Context(), c, d)
	switch {
	case err != nil:
		fmt.Fprintf(cmd.ErrOrStderr(), "⚠️ The delivery was not recorded: %v\n", err)
	case recorded:
		fmt.Fprintf(cmd.OutOrStdout(), "📊 Recorded %s in %s: %s, %ds\n", d.Service, d.Environment, d.Status, d.Duration)
		if link != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "🔗 %s\n", link)
			if err := c.Summary(fmt.Sprintf("📊 [%s in %s](%s)", d.Service, d.Environment, link)); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "⚠️ The run's summary wasn't written: %v\n", err)
			}
		}
	}
}

func (f *flags) bind(cmd *cobra.Command) {
	f.project.Bind(cmd.Flags())
	fs := cmd.Flags()
	fs.StringVar(&f.r.Service, "service", "", "the service's values key, such as api-staging; also its image's name")
	fs.StringVar(&f.target, "gitops", "", `where the image is written, as JSON, the "gitops" waas plan gives the service (default: the tag at services.<service>.tag under environment/<environment>)`)
	fs.StringVar(&f.registry, "registry", "", "where images go, registry/path: the image is <registry>/<service> (default: $ARTIFACT_REGISTRY)")
	fs.StringVar(&f.r.Tag, "tag", "", "this run's image tag (default: build-<run>-sha-<commit>)")
	fs.StringVar(&f.r.Commit, "commit", "", "the commit delivered (default: the CI's)")
	fs.StringVar(&f.repo, "gitops-repo", "", "the GitOps repository to clone: owner/name, or a git URL or path; $GIT_TOKEN signs in")
	fs.StringVar(&f.host, "gitops-host", "github.com", "the host of an owner/name --gitops-repo")
	fs.StringVar(&f.dir, "gitops-dir", "", "a checkout of the GitOps repository, instead of cloning one")
	fs.StringVar(&f.user, "git-user", "x-access-token", "the user $GIT_TOKEN goes with: x-access-token for GitHub, oauth2 for GitLab")
	fs.StringVar(&f.r.GitRef, "git-ref", "main", "the GitOps branch")
	fs.IntVar(&f.r.Attempts, "attempts", 3, "how many times to try the push")
	fs.StringVar(&f.author.Name, "author-name", "waas", "the GitOps commit's author")
	fs.StringVar(&f.author.Email, "author-email", "waas@users.noreply.github.com", "the GitOps commit author's email")
	fs.BoolVar(&f.promote, "promote", true, "false: always build, never promote")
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
	fs.StringVar(&f.dashboardURL, "dashboard-url", "", "a link to the delivery for the summary; {environment} and {app} are filled in")
	fs.BoolVar(&f.preflight, "preflight", true, "check the registry and the GitOps repository take pushes before building; false when the plan checked (a plan entry's \"preflight\")")
	fs.StringVar(&f.planned, "planned", "", `what an online plan decided for the service, as JSON: its matrix entry, or any object with its "action", "current" and "next". The delivery does that, or fails when the plan is stale`)
	fs.StringVar(&f.plan, "plan", "", "a plan file, as waas plan prints it: with --entry, it gives every flag not given")
	fs.StringVar(&f.entry, "entry", "", "the service's name in --plan")
	fs.StringVar(&f.serviceType, "service-type", "", "the service's type, for --result's record")
	fs.StringVar(&f.result, "result", "", "write how the delivery ended to this file, as JSON, for waas notify --results")
	fs.BoolVar(&f.insecure, "insecure", false, "allow plain HTTP, for a local registry")
	cmdutil.SecretsFlags(fs, &f.secrets)
}

// run builds the request and its systems from f, and delivers.
func run(cmd *cobra.Command, c ci.Context, f *flags) (dl.Result, error) {
	ctx, out := cmd.Context(), cmd.OutOrStdout()
	if (f.plan == "") != (f.entry == "") {
		return dl.Result{}, errors.New("deliver: --plan and --entry go together")
	}
	if f.plan != "" {
		if err := fromPlan(cmd.Flags(), f.plan, f.entry); err != nil {
			return dl.Result{}, err
		}
	}
	if err := cmdutil.LoadSecrets(cmd, c, f.secrets, secrets.Report); err != nil {
		return dl.Result{}, err
	}
	if f.registry == "" {
		f.registry = env.Get(env.ArtifactRegistry, "")
	}
	r := &f.r
	r.Environment = f.project.Environment()
	r.Preflighted = !f.preflight
	if f.planned != "" {
		var c services.Change
		if err := json.Unmarshal([]byte(f.planned), &c); err != nil {
			return dl.Result{}, fmt.Errorf("--planned: %w", err)
		}
		if c.Action != "" {
			r.Planned = &c
		}
	}
	if r.Service == "" || r.Environment == "" {
		return dl.Result{}, errors.New("deliver: --service and --environment are needed")
	}
	if f.registry == "" {
		return dl.Result{}, errors.New("deliver: --registry, or $ARTIFACT_REGISTRY")
	}
	r.Repository = strings.TrimSuffix(f.registry, "/") + "/" + r.Service
	if r.Commit == "" {
		r.Commit = c.Commit()
	}
	if r.Tag == "" {
		tag, err := dl.Tag(c.Run(), r.Commit)
		if err != nil {
			return dl.Result{}, fmt.Errorf("deliver: %w", err)
		}
		r.Tag = tag
	}
	var err error
	if r.Target, err = target(f.target, r.Service, r.Environment); err != nil {
		return dl.Result{}, err
	}
	if f.project.githubPackages {
		if f.project.s.PackageUser == "" {
			f.project.s.PackageUser = c.Event().Actor
		}
		added, err := build.GitHubPackages(f.project.s.PackageUser)
		if err != nil {
			return dl.Result{}, err
		}
		r.Image.Secrets = append(r.Image.Secrets, added...)
	}
	if r.Project, err = f.project.Project(); err != nil {
		return dl.Result{}, err
	}
	if r.Tests, err = services.ParseTests(f.testList); err != nil {
		return dl.Result{}, err
	}
	for _, kv := range f.buildArgs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return dl.Result{}, fmt.Errorf("--build-arg %q: KEY=VALUE", kv)
		}
		r.Image.BuildArgs = append(r.Image.BuildArgs, [2]string{k, v})
	}

	d := dl.Deps{Registry: registry.Remote{Insecure: f.insecure}, Builder: build.Docker{}, Out: out,
		Tests: runner{root: f.project.Root(), jig: f.jig, service: r.Service, toolchain: r.Project.Toolchain(), c: c, out: out}}
	if f.ghRepo == "" {
		f.ghRepo = c.Slug()
	}
	if d.Signer, d.Verifier, err = sign.From(f.signKey, f.keyless, f.identity, f.issuer, f.ghRepo); err != nil {
		return dl.Result{}, err
	}
	if f.fromService != "" && f.fromEnv != "" && f.promote {
		src := &dl.Source{Service: f.fromService, Environment: f.fromEnv, Repository: strings.TrimSuffix(f.registry, "/") + "/" + f.fromService}
		if src.Target, err = target(f.fromTarget, f.fromService, f.fromEnv); err != nil {
			return dl.Result{}, err
		}
		r.Promote = src
		if d.Compare, err = source.For(c, f.compare, "", env.Get(env.GitHubToken, ""), ""); err != nil {
			return dl.Result{}, err
		}
	}

	g, done, err := gitops.Checkout(ctx, gitops.Source{Dir: f.dir, Repo: f.repo, Host: f.host, Ref: r.GitRef,
		User: f.user, Token: env.Get(env.GitToken, ""), Author: f.author})
	if err != nil {
		return dl.Result{}, fmt.Errorf("deliver: %w", err)
	}
	defer done()
	d.GitOpsDir, d.Git = g.Dir, g
	return dl.Run(ctx, *r, d)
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

// runner runs the tests, reporting to the CI.
type runner struct {
	root, jig, service string
	toolchain          build.Toolchain
	c                  ci.Context
	out                io.Writer
}

var _ dl.Tester = runner{}

func (t runner) Check(all []services.Test) error {
	return tests.Check(tests.Options{Root: t.root, Toolchain: t.toolchain}, all)
}

func (t runner) Run(ctx context.Context, ts []services.Test, p services.Phase, image string) error {
	return runTests(ctx, t.c, ts, tests.Options{Root: t.root, Phase: p, Service: t.service, Image: image,
		Toolchain: t.toolchain, Jig: t.jig, Out: t.out})
}

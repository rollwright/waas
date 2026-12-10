package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	dl "github.com/rollwright/waas/internal/deliver"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/gitops"
	pl "github.com/rollwright/waas/internal/pipeline"
	"github.com/rollwright/waas/internal/registry"
	"github.com/rollwright/waas/internal/secrets"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/source"
)

// onlineFlags are what an online plan reaches: the GitOps repository, the
// registry, and the commits.
type onlineFlags struct {
	offline, insecure bool
	registry          string
	gitops            gitops.Source
	tag, commit       string
	compare           string
	secrets           secrets.From
}

func planCmd(a *app) *cobra.Command {
	var r services.Request
	var branch, merged string
	var o onlineFlags
	var pipeline, from, dir string
	var includes []string
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "what a push delivers: its branch's environment, and what each service there will do",
		Long: `Plans a push, as terraform plan does: the environment its branch delivers to,
and for each service there what will happen before it does.

Online (the default), it reads the GitOps repository and the commits: each
service is unchanged (its values hold this run's image already), promoted
(the environment before runs an image of this commit) or built. Only those
that change are in the matrix. Their pushes are checked too, the registry
for each image and the GitOps repository once, so a missing permission
fails here, before any delivery starts; each entry then carries "preflight"
and its delivery skips the check. Every check runs, and each failure is
listed.

The services file is -f (by default the repository's name) or else the
repository's entries in --catalog, both in --services-dir, of this
repository or, with --services-from gitops, of the GitOps repository: it is
cloned with $GIT_TOKEN, once, for the online plan too. Without a token a
polyrepo delivers by its name alone. Every problem with the file is
listed, as waas validate does.

--offline plans from the services file alone, without credentials: every
service is in the matrix, as it delivers.

--secrets-from loads $ARTIFACT_REGISTRY and $GIT_TOKEN first, from the
environment, Vault or Google's Secret Manager, only when the push delivers
and the plan is online. Without it the environment is read as it is.

Either way the environment's deliver_on applies first: under "merged" (the
default) a push that isn't a merged pull or merge request's delivers
nowhere. It is a shorthand or an object of conditions, every one set to
hold:

  merged    {"merged": true}: only a merged pull or merge request's commit
  push      {}: every push
  {"merged": true, "message": {"contains": "[deliver]"}}
            message also takes starts_with and matches (a regexp)

Whether the commit is a merged request's is asked of the forge: GitHub's API
with $WAAS_GITHUB_TOKEN, GitLab's with $WAAS_GITLAB_TOKEN. Without the token,
or outside GitHub and GitLab, the commit's message is read: GitHub's "Merge
pull request #N" and squashed "title (#N)", GitLab's "See merge request".
--merged (or $WAAS_MERGED) says so instead.

--gitlab-pipeline writes a GitLab child pipeline as well: a job per service
that changes, "deliver <name>", extending .waas-deliver with WAAS_ENTRY set
to its name, then "notify", extending .waas-notify. --gitlab-include names
the files defining those two jobs.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !r.Monorepo && r.Service == "" {
				return errors.New("plan: a polyrepo (--monorepo=false) needs --service")
			}
			cmdutil.Fill(&r, a.ci)
			if branch == "" {
				branch = a.ci.Branch()
			}
			// The services file: in this repository, or in the GitOps
			// repository, cloned once for the plan to read too.
			loaded, base, reachable := false, ".", true
			switch from {
			case services.FromRepository:
			case services.FromGitOps:
				if err := cmdutil.LoadSecrets(cmd, a.ci, o.secrets, nil); err != nil {
					return err
				}
				loaded = true
				o.gitops.Token = env.Get(env.GitToken, "")
				if reachable = o.gitops.Dir != "" || o.gitops.Token != ""; reachable {
					g, done, err := gitops.Checkout(cmd.Context(), o.gitops)
					if err != nil {
						return fmt.Errorf("plan: the services file: %w", err)
					}
					defer done()
					o.gitops.Dir, base = g.Dir, g.Dir
				}
			default:
				return fmt.Errorf("--services-from %q: %s or %s", from, services.FromRepository, services.FromGitOps)
			}
			at, err := services.Dir(from, base, dir)
			if err != nil {
				return err
			}
			r, err = r.Reach(at, reachable)
			if err != nil {
				return err
			}
			if r.ByName {
				fmt.Fprintf(cmd.ErrOrStderr(), "ℹ️ No services file to read: delivering %s by its name\n", r.Service)
			}
			p, err := services.PlanPush(r, branch)
			if err != nil {
				return err
			}
			if err := p.Admit(commitOf(cmd, a, merged)); err != nil {
				return err
			}
			if !o.offline && p.Deliver {
				if !loaded {
					if err := cmdutil.LoadSecrets(cmd, a.ci, o.secrets, nil); err != nil {
						return err
					}
				}
				if err := planOnline(cmd, a, p, o); err != nil {
					return err
				}
			}
			work := p.Work()
			list, _ := json.Marshal(work)
			from := services.Environment{}
			if p.PromoteFrom != nil {
				from = *p.PromoteFrom
			}
			outs := append(matrixOutputs(p.Matrix),
				[2]string{"deliver", strconv.FormatBool(p.Deliver && len(work) > 0)},
				[2]string{"changes", strconv.Itoa(len(work))},
				[2]string{"environment", p.Name},
				[2]string{"trigger", p.Trigger},
				[2]string{"domain", p.Domain},
				[2]string{"config", p.BuildConfiguration},
				[2]string{"matrix", string(list)},
				[2]string{"promote_from_environment", from.Name},
				[2]string{"promote_from_domain", from.Domain},
			)
			outs = append(outs, signingOutputs(p.Signing)...)
			if err := a.ci.Output(outs...); err != nil {
				return err
			}
			if err := a.ci.Summary(planSummary(branch, p)); err != nil {
				return err
			}
			if p.Online {
				fmt.Fprint(cmd.ErrOrStderr(), planChanges(p))
			}
			if pipeline != "" {
				out, err := pl.GitLab(*p, includes)
				if err != nil {
					return err
				}
				if err := os.WriteFile(pipeline, []byte(out), 0o644); err != nil {
					return err
				}
			}
			return cmdutil.PrintJSON(cmd.OutOrStdout(), p)
		},
	}
	cmdutil.RequestFlags(cmd.Flags(), &r)
	fs := cmd.Flags()
	fs.StringVar(&from, "services-from", services.FromRepository, "where the services file is: repository (this one) or gitops (the GitOps repository, cloned with $GIT_TOKEN)")
	fs.StringVar(&dir, "services-dir", "", "the directory -f and --catalog are in, there")
	fs.StringVar(&branch, "branch", "", "the branch pushed to (default: the CI's, else git's current branch)")
	mergedFlag(fs, &merged)
	fs.BoolVar(&o.offline, "offline", false, "plan from the services file alone: no GitOps repository, registry or credentials; every service delivers")
	fs.StringVar(&o.registry, "registry", "", "where images go, registry/path: a service's image is <registry>/<name>-<domain> (default: $ARTIFACT_REGISTRY)")
	fs.StringVar(&o.gitops.Repo, "gitops-repo", "", "the GitOps repository to clone: owner/name, or a git URL or path; $GIT_TOKEN signs in")
	fs.StringVar(&o.gitops.Host, "gitops-host", "github.com", "the host of an owner/name --gitops-repo")
	fs.StringVar(&o.gitops.Dir, "gitops-dir", "", "a checkout of the GitOps repository, instead of cloning one")
	fs.StringVar(&o.gitops.User, "git-user", "x-access-token", "the user $GIT_TOKEN goes with: x-access-token for GitHub, oauth2 for GitLab")
	fs.StringVar(&o.gitops.Ref, "git-ref", "main", "the GitOps branch")
	fs.StringVar(&o.tag, "tag", "", "this run's image tag (default: build-<run>-sha-<commit>, as waas deliver makes it)")
	fs.StringVar(&o.commit, "commit", "", "the commit delivered (default: the CI's)")
	fs.StringVar(&o.compare, "compare", "", "how commits are compared for promotion: github or git (default: github inside GitHub Actions, else git); github reads $WAAS_GITHUB_TOKEN")
	fs.BoolVar(&o.insecure, "insecure", false, "allow plain HTTP, for a local registry")
	fs.StringVar(&pipeline, "gitlab-pipeline", "", "also write a GitLab child pipeline delivering the plan to this file: a job per service that changes, then notify")
	fs.StringArrayVar(&includes, "gitlab-include", nil, "a file the pipeline includes, defining .waas-deliver and .waas-notify: a URL, or a GitLab include entry as JSON; repeat for more")
	cmdutil.SecretsFlags(fs, &o.secrets)
	return cmd
}

// planOnline wires o's systems and decides p's services with them.
func planOnline(cmd *cobra.Command, a *app, p *services.Plan, o onlineFlags) error {
	if o.registry == "" {
		o.registry = env.Get(env.ArtifactRegistry, "")
	}
	if o.registry == "" {
		return fmt.Errorf("plan: --registry, or $%s, or --offline", env.ArtifactRegistry)
	}
	if o.commit == "" {
		o.commit = a.ci.Commit()
	}
	if o.tag == "" {
		tag, err := dl.Tag(a.ci.Run(), o.commit)
		if err != nil {
			return fmt.Errorf("plan: %w", err)
		}
		o.tag = tag
	}
	o.gitops.Token = env.Get(env.GitToken, "")
	g, done, err := gitops.Checkout(cmd.Context(), o.gitops)
	if err != nil {
		return fmt.Errorf("plan: %w (or --offline)", err)
	}
	defer done()
	d := dl.Deps{GitOpsDir: g.Dir, Git: g, Registry: registry.Remote{Insecure: o.insecure}}
	if p.PromoteFrom != nil {
		if d.Compare, err = source.For(a.ci, o.compare, "", env.Get(env.GitHubToken, ""), ""); err != nil {
			return err
		}
	}
	return dl.PlanOnline(cmd.Context(), p, dl.Online{Registry: o.registry, Tag: o.tag, Commit: o.commit, Deps: d})
}

// mergedFlag is --merged, defaulted from $WAAS_MERGED.
func mergedFlag(fs *pflag.FlagSet, merged *string) {
	fs.StringVar(merged, "merged", env.Get(env.Merged, ""),
		"true or false: whether the push is a merged pull or merge request's, instead of asking the CI (default: $WAAS_MERGED)")
}

// commitOf is the commit pushed, as the CI says: its message, and whether
// it merged a request (flag when given).
func commitOf(cmd *cobra.Command, a *app, flag string) services.Commit {
	return services.Commit{Message: a.ci.Event().Message, Merged: func() (bool, error) {
		if flag != "" {
			ok, err := strconv.ParseBool(flag)
			if err != nil {
				return false, fmt.Errorf("--merged %q: true or false", flag)
			}
			return ok, nil
		}
		return a.ci.Merged(cmd.Context())
	}}
}

package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/services"
)

func triggerCmd(a *app) *cobra.Command {
	var r services.Request
	var branch, merged string
	cmd := &cobra.Command{
		Use:   "trigger",
		Short: "whether a push delivers: its branch's environment, and that environment's deliver_on",
		Long: `Says whether a push delivers, before anything costly runs: the environment its
branch delivers to, from the services file, and that environment's
deliver_on (its own, else metadata.deliver_on, else merged). It is a
shorthand or an object of conditions, every one set to hold:

  merged    {"merged": true}: only a merged pull or merge request's commit
  push      {}: every push
  {"merged": true, "message": {"contains": "[deliver]"}}
            message also takes starts_with and matches (a regexp)

Whether the commit is a merged request's is asked of the forge: GitHub's API
with $WAAS_GITHUB_TOKEN, GitLab's with $WAAS_GITLAB_TOKEN. Without the token,
or outside GitHub and GitLab, the commit's message is read: GitHub's "Merge
pull request #N" and squashed "title (#N)", GitLab's "See merge request".
--merged (or $WAAS_MERGED) says so instead.

Outputs deliver (true or false), environment and trigger (why). waas plan
applies the same rule; this is the cheap check that comes first.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmdutil.CheckRequest("trigger", r); err != nil {
				return err
			}
			cmdutil.Fill(&r, a.ci)
			if branch == "" {
				branch = a.ci.Branch()
			}
			p, err := services.PlanPush(r, branch)
			if err != nil {
				return err
			}
			if err := p.Admit(commitOf(cmd, a, merged)); err != nil {
				return err
			}
			why := p.Trigger
			if why == "" {
				why = "no environment takes " + branch
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "deliver: %t: %s\n", p.Deliver, why)
			if err := a.ci.Output([2]string{"deliver", strconv.FormatBool(p.Deliver)},
				[2]string{"environment", p.Name}, [2]string{"trigger", why}); err != nil {
				return err
			}
			return cmdutil.PrintJSON(cmd.OutOrStdout(), map[string]any{
				"deliver": p.Deliver, "branch": branch, "environment": p.Name, "deliver_on": p.DeliverOn, "trigger": why})
		},
	}
	cmdutil.RequestFlags(cmd.Flags(), &r)
	fs := cmd.Flags()
	fs.StringVar(&branch, "branch", "", "the branch pushed to (default: the CI's, else git's current branch)")
	mergedFlag(fs, &merged)
	return cmd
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

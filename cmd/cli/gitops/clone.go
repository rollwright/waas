package gitops

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/gitops"
)

// CloneCmd is waas gitops clone.
func CloneCmd(func() ci.Context) *cobra.Command {
	var host, ref, user string
	cmd := &cobra.Command{
		Use:   "clone REPO DIR",
		Short: "clone the GitOps repository, signed in with $GIT_TOKEN",
		Long: `Clones REPO's --git-ref shallowly into DIR. REPO is owner/name on --gitops-host,
or a git URL. $GIT_TOKEN, when set, signs in: sent as an HTTP header with
--git-user, kept in the clone's configuration, never in the URL. For a
services file kept in the GitOps repository, outside GitHub Actions.`,
		Example: `  waas gitops clone acme/gitops gitops --gitops-host gitlab.com --git-user oauth2`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := gitops.Clone(cmd.Context(), args[0], host, ref, args[1], user, env.Get(env.GitToken, "")); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Cloned %s (%s) into %s\n", args[0], ref, args[1])
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&host, "gitops-host", "github.com", "the host of an owner/name REPO")
	f.StringVar(&ref, "git-ref", "main", "the branch")
	f.StringVar(&user, "git-user", "x-access-token", "the user $GIT_TOKEN goes with: x-access-token for GitHub, oauth2 for GitLab")
	return cmd
}

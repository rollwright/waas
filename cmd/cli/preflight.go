package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/registry"
)

func preflightCmd() *cobra.Command {
	var repository, dir string
	var insecure bool
	cmd := &cobra.Command{
		Use:   "preflight",
		Short: "before a build, check that its image can be pushed and its tag written",
		Long: `Checks, pushing nothing, that the registry accepts images for --registry
(registry/name) and that the GitOps checkout in --gitops-dir can push. Run
before a build, it fails in seconds where the build would fail at its end.
Every check runs, and each failure is listed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if repository == "" && dir == "" {
				return errors.New("preflight: give --registry, --gitops-dir or both")
			}
			ctx := cmd.Context()
			var errs []error
			if repository != "" {
				if err := (registry.Remote{Insecure: insecure}).CheckPush(ctx, repository); err != nil {
					errs = append(errs, err)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "✅ The registry accepts %s\n", repository)
				}
			}
			if dir != "" {
				if err := (gitops.Git{Dir: dir}).CanPush(ctx); err != nil {
					errs = append(errs, fmt.Errorf("the GitOps repository: %w", err))
				} else {
					fmt.Fprintln(cmd.OutOrStdout(), "✅ The GitOps repository accepts pushes")
				}
			}
			return errors.Join(errs...)
		},
	}
	f := cmd.Flags()
	f.StringVar(&repository, "registry", "", "the image's repository, registry/name")
	f.StringVar(&dir, "gitops-dir", "", "the checkout of the GitOps repository")
	f.BoolVar(&insecure, "insecure", false, "allow plain HTTP, for a local registry")
	return cmd
}

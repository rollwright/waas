// Package registry is the waas registry command: what an image registry
// holds, and copying between registries, with the credentials docker or
// Google's application default credentials give.
package registry

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/registry"
)

// Command is waas registry. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	var insecure bool
	reg := func() registry.Registry { return registry.Remote{Insecure: insecure} }
	cmd := &cobra.Command{
		Use:   "registry",
		Short: "ask an image registry about images, and copy them",
	}
	cmd.PersistentFlags().BoolVar(&insecure, "insecure", false, "allow plain HTTP, for a local registry")
	cmd.AddCommand(
		&cobra.Command{
			Use:   "digest IMAGE",
			Short: "the image's digest, sha256:…",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				d, err := reg().Digest(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), d)
				return getCI().Output([2]string{"digest", d})
			},
		},
		&cobra.Command{
			Use:   "exists IMAGE",
			Short: "whether the image is in the registry",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				ok, err := reg().Exists(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), ok)
				return getCI().Output([2]string{"exists", strconv.FormatBool(ok)})
			},
		},
		&cobra.Command{
			Use:   "copy SOURCE DESTINATION",
			Short: "copy an image; inside one registry its layers are mounted, not pulled",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := reg().Copy(cmd.Context(), args[0], args[1]); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "✅ Copied %s to %s\n", args[0], args[1])
				return nil
			},
		},
		&cobra.Command{
			Use:   "check-push REPOSITORY",
			Short: "check that images can be pushed to the repository, registry/name, pushing none",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := reg().CheckPush(cmd.Context(), args[0]); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "✅ Can push to %s\n", args[0])
				return nil
			},
		},
	)
	return cmd
}

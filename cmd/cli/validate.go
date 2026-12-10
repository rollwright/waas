package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/services"
)

func validateCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "check a services file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := services.Load(file)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "✅ %s: %s, %s\n", f.Path, cmdutil.Count(len(f.Services), "service"), cmdutil.Count(len(f.Environments), "environment"))
			return err
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "services", "services file, YAML or JSON; the extension may be left off")
	return cmd
}

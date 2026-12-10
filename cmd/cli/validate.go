package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/config"
	"github.com/rollwright/waas/internal/services"
)

func validateCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "check waas.yaml, and the services file it names",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, _ := cmd.Flags().GetString("file")
			c, err := config.Local(path)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if c != nil {
				fmt.Fprintln(out, "✅ waas.yaml")
			}
			if file == "" {
				file = c.ServicesFile()
			}
			if file == "" {
				file = "services"
			}
			f, err := services.Load(file)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "✅ %s: %s, %s\n", f.Path, cmdutil.Count(len(f.Services), "service"), cmdutil.Count(len(f.Environments), "environment"))
			return err
		},
	}
	cmd.Flags().StringVar(&file, "services-file", "", "the services file, YAML or JSON, the extension optional (default: the one waas.yaml names, else services)")
	return cmd
}

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/services"
)

func matrixCmd(a *app) *cobra.Command {
	var r services.Request
	var envs string
	cmd := &cobra.Command{
		Use:   "matrix",
		Short: "what a repository delivers, per environment",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmdutil.CheckRequest("matrix", r); err != nil {
				return err
			}
			cmdutil.Fill(&r, a.ci)
			r.Environments = splitList(envs)
			m, err := services.Resolve(r)
			if err != nil {
				return err
			}
			summary := fmt.Sprintf("## Services\n\n%s from `%s`\n\n| Environment | Services |\n|---|---|\n", count(len(m.All), "service"), cmdutil.SourceOf(m))
			for _, env := range sortedKeys(m.Environments) {
				summary += fmt.Sprintf("| %s | %d |\n", env, len(m.Environments[env]))
			}
			if err := a.ci.Output(matrixOutputs(m)...); err != nil {
				return err
			}
			if err := a.ci.Summary(summary); err != nil {
				return err
			}
			return cmdutil.PrintJSON(cmd.OutOrStdout(), m)
		},
	}
	cmdutil.RequestFlags(cmd.Flags(), &r)
	cmd.Flags().StringVar(&envs, "environments", "", "environments to list services for, comma-separated (default: the file's metadata.environments, else staging,production)")
	return cmd
}

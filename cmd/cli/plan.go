package cli

import (
	"encoding/json"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/services"
)

func planCmd(a *app) *cobra.Command {
	var r services.Request
	var branch string
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "what a push deploys: its branch's environment and the services there",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmdutil.CheckRequest("plan", r); err != nil {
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
			list, _ := json.Marshal(p.Services)
			from := services.Environment{}
			if p.PromoteFrom != nil {
				from = *p.PromoteFrom
			}
			outs := append(matrixOutputs(p.Matrix),
				[2]string{"deploy", strconv.FormatBool(p.Deploy)},
				[2]string{"environment", p.Name},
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
			return cmdutil.PrintJSON(cmd.OutOrStdout(), p)
		},
	}
	cmdutil.RequestFlags(cmd.Flags(), &r)
	cmd.Flags().StringVar(&branch, "branch", "", "the branch pushed to (default: the CI's, else git's current branch)")
	return cmd
}

package cli

import (
	"encoding/json"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/actions"
	"github.com/rollwright/waas/internal/services"
)

func planCmd() *cobra.Command {
	var r services.Request
	var branch string
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "what a push deploys: its branch's environment and the services there",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkRequest("plan", r); err != nil {
				return err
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
			if err := actions.Output(outs...); err != nil {
				return err
			}
			if err := actions.Summary(planSummary(branch, p)); err != nil {
				return err
			}
			return printJSON(cmd.OutOrStdout(), p)
		},
	}
	requestFlags(cmd.Flags(), &r)
	cmd.Flags().StringVar(&branch, "branch", os.Getenv("GITHUB_REF_NAME"), "the branch pushed to (default: $GITHUB_REF_NAME)")
	return cmd
}

package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/build"
	"github.com/rollwright/waas/cmd/cli/deliver"
	"github.com/rollwright/waas/cmd/cli/gitops"
	"github.com/rollwright/waas/cmd/cli/image"
	"github.com/rollwright/waas/cmd/cli/metrics"
	"github.com/rollwright/waas/cmd/cli/notify"
	"github.com/rollwright/waas/cmd/cli/promote"
	"github.com/rollwright/waas/cmd/cli/secrets"
	"github.com/rollwright/waas/cmd/cli/test"
	"github.com/rollwright/waas/internal/ci"
)

// binary is the program's name, as it prints it.
const binary = "waas"

// app is what every command shares: the CI it runs in, set before it runs.
type app struct {
	ciName string
	ci     ci.Context
}

// Command is the waas command: validate, plan, matrix, test, gitops,
// promote, build, image, deliver, secrets, metrics, notify, pipeline,
// preflight and version.
func Command() *cobra.Command {
	a := &app{}
	cmd := &cobra.Command{
		Use:           binary,
		Short:         "waas does the data work of WaaS's workflows",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			var err error
			a.ci, err = ci.New(a.ciName, os.Getenv, cmd.ErrOrStderr())
			return err
		},
	}
	getCI := func() ci.Context { return a.ci }
	cmd.PersistentFlags().StringVar(&a.ciName, "ci", "", "the CI this runs in: github, gitlab or plain (default: detected from GITHUB_ACTIONS and GITLAB_CI, else plain)")
	cmd.AddCommand(
		validateCmd(), triggerCmd(a), planCmd(a),
		matrixCmd(a), test.Command(getCI),
		gitops.Command(getCI), promote.Command(getCI),
		build.Command(getCI), image.Command(getCI), deliver.Command(getCI), secrets.Command(getCI),
		metrics.Command(getCI), notify.Command(getCI), pipelineCmd(), preflightCmd(), versionCmd(),
	)
	return cmd
}

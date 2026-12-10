package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/deliver"
	"github.com/rollwright/waas/cmd/cli/notify"
	"github.com/rollwright/waas/cmd/cli/plan"
	"github.com/rollwright/waas/internal/ci"
)

// binary is the program's name, as it prints it.
const binary = "waas"

// app is what every command shares: the CI it runs in, set before it runs.
type app struct {
	ciName string
	ci     ci.Context
}

// Command is the waas command: validate, plan and deliver, then notify, and
// version.
func Command() *cobra.Command {
	a := &app{}
	cmd := &cobra.Command{
		Use:           binary,
		Short:         "waas plans a push and delivers it to GitOps",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			var err error
			a.ci, err = ci.New(a.ciName, os.Getenv, cmd.ErrOrStderr())
			return err
		},
	}
	getCI := func() ci.Context { return a.ci }
	cmd.PersistentFlags().StringP("file", "f", "", "WaaS's settings, waas.yaml, or a directory holding one; a flag given wins over it (default: the working directory's, when there is one)")
	cmd.PersistentFlags().StringVar(&a.ciName, "ci", "", "the CI this runs in: github, gitlab or plain (default: detected from GITHUB_ACTIONS and GITLAB_CI, else plain)")
	cmd.AddCommand(
		validateCmd(),
		versionCmd(),
		plan.Command(getCI),
		deliver.Command(getCI),
		notify.Command(getCI),
	)
	return cmd
}

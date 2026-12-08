package gitops

import (
	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/ci"
)

// TargetCmd is waas gitops target.
func TargetCmd(getCI func() ci.Context) *cobra.Command {
	var w Where
	cmd := &cobra.Command{
		Use:   "target",
		Short: "the checked target: the path to check out, the key and the fields",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, _, err := w.Resolve()
			if err != nil {
				return err
			}
			if err := getCI().Output(targetOutputs(t)...); err != nil {
				return err
			}
			return cmdutil.PrintJSON(cmd.OutOrStdout(), t)
		},
	}
	w.Flags(cmd.Flags())
	return cmd
}

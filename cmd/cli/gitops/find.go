package gitops

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
)

// FindCmd is waas gitops find.
func FindCmd(getCI func() ci.Context) *cobra.Command {
	var w where
	mustExist := true
	cmd := &cobra.Command{
		Use:   "find",
		Short: "the values file holding the service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t, _, err := w.resolve()
			if err != nil {
				return err
			}
			_, _, file, _, err := w.find()
			if ok, err := found(err, mustExist, cmd); !ok {
				if err == nil {
					err = getCI().Output(append(targetOutputs(t), [2]string{"found", "false"}, [2]string{"file", ""})...)
				}
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "✅ Values file: %s (%s)\n", file, t.Key)
			return getCI().Output(append(targetOutputs(t), [2]string{"found", "true"}, [2]string{"file", file})...)
		},
	}
	w.flags(cmd.Flags())
	cmd.Flags().BoolVar(&mustExist, "must-exist", true, "fail unless exactly one values file holds the service; false: found=false instead")
	return cmd
}

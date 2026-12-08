package gitops

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/gitops"
)

// GetCmd is waas gitops get.
func GetCmd(getCI func() ci.Context) *cobra.Command {
	var w Where
	mustExist := true
	cmd := &cobra.Command{
		Use:   "get",
		Short: "the image the values hold: its tag and repository",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, p, file, doc, err := w.Find()
			if ok, err := found(err, mustExist, cmd); !ok {
				if err == nil {
					err = getCI().Output([2]string{"found", "false"}, [2]string{"file", ""}, [2]string{"tag", ""}, [2]string{"repository", ""})
				}
				return err
			}
			img, err := gitops.Read(doc, p)
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if err := getCI().Output([2]string{"found", "true"}, [2]string{"file", file}, [2]string{"tag", img.Tag}, [2]string{"repository", img.Repository}); err != nil {
				return err
			}
			return cmdutil.PrintJSON(cmd.OutOrStdout(), map[string]string{"file": file, "tag": img.Tag, "repository": img.Repository})
		},
	}
	w.Flags(cmd.Flags())
	cmd.Flags().BoolVar(&mustExist, "must-exist", true, "fail unless exactly one values file holds the service; false: found=false instead")
	return cmd
}

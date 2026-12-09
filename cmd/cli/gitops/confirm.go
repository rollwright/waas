package gitops

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/gitops"
)

// ConfirmCmd is waas gitops confirm.
func ConfirmCmd(getCI func() ci.Context) *cobra.Command {
	var w Where
	var d deliver
	cmd := &cobra.Command{
		Use:   "confirm",
		Short: "whether the values already hold this image (a re-run skips the build)",
		Long: `Says whether the values already hold the image: every field the target writes
but the digest, which is only known once the image is built. A target writing
only the digest never holds it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, p, file, doc, err := w.Find()
			if err != nil {
				return err
			}
			same, err := gitops.Holds(doc, p, d.image)
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if err := getCI().Output([2]string{"no-changes", strconv.FormatBool(same)}, [2]string{"file", file}); err != nil {
				return err
			}
			if !same {
				fmt.Fprintln(cmd.OutOrStdout(), "ℹ️ Updating to this run's image")
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), "✅ The values already hold this run's image")
			return getCI().Summary(deliverSummary(getCI(), w, d, file, d.image.Shown(p), "unchanged, the tag is already set"))
		},
	}
	w.Flags(cmd.Flags())
	d.flags(cmd.Flags())
	return cmd
}

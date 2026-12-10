package cmdutil

import (
	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/config"
)

// ApplyConfig fills cmd's flags not given from the repository's waas.yaml
// (--config, else the working directory's), then gives each flag given
// empty its default.
func ApplyConfig(cmd *cobra.Command) error {
	path, _ := cmd.Flags().GetString("config")
	c, err := config.Local(path)
	if err != nil {
		return err
	}
	if err := c.Apply(cmd.Flags()); err != nil {
		return err
	}
	return config.Defaults(cmd.Flags())
}

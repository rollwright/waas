package cli

import (
	"github.com/spf13/cobra"
)

// binary is the program's name, as it prints it.
const binary = "waas"

// Command is the waas command: validate, plan, matrix, test and version.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:           binary,
		Short:         "waas does the data work of WaaS's workflows",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.AddCommand(validateCmd(), planCmd(), matrixCmd(), testCmd(), versionCmd())
	return cmd
}

// Package image is the waas image command: building an image, its digest,
// whether it exists, copying it, the right to push, and signing and
// verifying it. The
// registry is any OCI registry, signed in to with the credentials Docker has
// (docker login, credential helpers) and, for Google's registries, Google's
// application default credentials.
package image

import (
	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
)

// Command is waas image. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	var insecure bool
	cmd := &cobra.Command{
		Use:   "image",
		Short: "build an image, ask about it, copy it, sign it and verify it",
	}
	cmd.PersistentFlags().BoolVar(&insecure, "insecure", false, "allow plain HTTP, for a local registry")
	cmd.AddCommand(registryCmds(getCI, &insecure)...)
	cmd.AddCommand(buildCmd(getCI), signCmd(getCI, &insecure), verifyCmd(getCI, &insecure))
	return cmd
}

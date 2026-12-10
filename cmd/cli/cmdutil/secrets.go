package cmdutil

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/ci"

	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/secrets"
)

// SecretsFlags are the flags saying where a command's secrets come from:
// --secrets-from and the source's own.
func SecretsFlags(fs *pflag.FlagSet, f *secrets.From) {
	fs.StringVar(&f.Kind, "secrets-from", "", "load the secrets from env, vault or gcp first (default: none, the environment as it is)")
	fs.StringVar(&f.Vault.Addr, "vault-addr", env.Get(env.VaultAddr, ""), "Vault's address (default: $VAULT_ADDR)")
	fs.StringVar(&f.Vault.Path, "vault-path", "", "the secret holding the names as keys, as the API reads it: secret/data/<name> for KV 2")
	fs.StringVar(&f.Vault.Role, "vault-role", "", "the JWT role to log in as, with the CI's OIDC token ($VAULT_TOKEN instead signs in with a token)")
	fs.StringVar(&f.Vault.Mount, "vault-mount", "jwt", "the JWT auth method's path")
	fs.StringVar(&f.Audience, "vault-audience", "", "the OIDC token's audience, as the Vault role binds it (default: the CI's)")
	fs.StringVar(&f.GCP.Project, "gcp-project", "", "the Google Cloud project holding the secrets, each named as its variable")
	fs.StringVar(&f.GCP.Version, "gcp-version", "latest", "the secrets' version")
}

// LoadSecrets loads secrets.Deliver, and each of optional that's there, as
// from says, and says which it loaded.
func LoadSecrets(cmd *cobra.Command, c ci.Context, from secrets.From, optional []string) error {
	loaded, where, err := from.Apply(cmd.Context(), c, secrets.Deliver, optional)
	if err != nil {
		return err
	}
	if len(loaded) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "✅ Loaded %s from %s\n", strings.Join(loaded, ", "), where)
	}
	return nil
}

// Package secrets is waas secrets: loading what a delivery needs from where
// the client keeps it.
package secrets

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/secrets"
)

// Command is waas secrets. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secrets",
		Short: "load what a delivery needs from the environment, Vault or Google's Secret Manager",
	}
	cmd.AddCommand(loadCmd(getCI))
	return cmd
}

func loadCmd(getCI func() ci.Context) *cobra.Command {
	var from string
	var names, optional, visible []string
	var v secrets.Vault
	var audience string
	var g secrets.GCP
	cmd := &cobra.Command{
		Use:   "load",
		Short: "load the delivery's secrets and hand them to the steps after",
		Long: `Loads each --name (by default what a delivery needs: ` + strings.Join(secrets.Deliver, ", ") + `),
and each --optional name that's there (by default where a delivery's record goes:
` + strings.Join(secrets.Report, ", ") + `), --from one place:

  env    the environment: checks every name is set
  vault  keys of the secret at --vault-path (KV 1 or 2), signed in with
         $VAULT_TOKEN, or else with the CI's OIDC token as a JWT for
         --vault-role (GitLab and plain shells: $WAAS_ID_TOKEN)
  gcp    secrets of Google's Secret Manager in --gcp-project, each named as
         the variable, with Google's application default credentials

Every --name must be there: the error lists all that aren't. In GitHub Actions
the values become the next steps' environment, masked in the log but the
--visible ones (by default the addresses: ` + strings.Join(secrets.Visible, ", ") + `); anywhere
else they are printed as export lines, for eval "$(waas secrets load …)".
Values are never logged.`,
		Example: `  waas secrets load --from vault --vault-addr https://vault.example --vault-path secret/data/shop --vault-role deliver
  eval "$(waas secrets load --from gcp --gcp-project shop --name GIT_TOKEN)"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := getCI()
			var src secrets.Source
			where := from
			switch from {
			case "env":
				src, where = secrets.Env{}, "the environment"
			case "vault":
				v.Token = env.Get(env.VaultToken, "")
				v.JWT = func(ctx context.Context) (string, error) { return c.IDToken(ctx, audience) }
				src, where = v, "Vault's "+v.Path
			case "gcp":
				src, where = g, "Secret Manager in "+g.Project
			default:
				return fmt.Errorf("--from %q: use env, vault or gcp", from)
			}
			values, err := secrets.Load(cmd.Context(), src, where, names, optional)
			if err != nil {
				return err
			}
			set, err := c.SetEnv(values, visible)
			if err != nil {
				return err
			}
			if !set {
				printExports(cmd.OutOrStdout(), values)
			}
			loaded := make([]string, len(values))
			for i, kv := range values {
				loaded[i] = kv[0]
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "✅ Loaded %s from %s\n", strings.Join(loaded, ", "), where)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&from, "from", "env", "where the secrets are: env, vault or gcp")
	f.StringSliceVar(&names, "name", secrets.Deliver, "a name to load; repeat or comma-separate")
	f.StringSliceVar(&optional, "optional", secrets.Report, "a name to load when it's there; repeat or comma-separate")
	f.StringSliceVar(&visible, "visible", secrets.Visible, "a name whose value isn't masked: an address, not a secret; repeat or comma-separate")
	f.StringVar(&v.Addr, "vault-addr", env.Get(env.VaultAddr, ""), "Vault's address (default: $VAULT_ADDR)")
	f.StringVar(&v.Path, "vault-path", "", "the secret holding the names as keys, as the API reads it: secret/data/<name> for KV 2")
	f.StringVar(&v.Role, "vault-role", "", "the JWT role to log in as, with the CI's OIDC token")
	f.StringVar(&v.Mount, "vault-mount", "jwt", "the JWT auth method's path")
	f.StringVar(&audience, "audience", "", "the OIDC token's audience, as the Vault role binds it (default: the CI's)")
	f.StringVar(&g.Project, "gcp-project", "", "the Google Cloud project holding the secrets")
	f.StringVar(&g.Version, "gcp-version", "latest", "the secrets' version")
	return cmd
}

// printExports writes values as shell export lines, single-quoted.
func printExports(w io.Writer, values [][2]string) {
	for _, kv := range values {
		fmt.Fprintf(w, "export %s='%s'\n", kv[0], strings.ReplaceAll(kv[1], "'", `'\''`))
	}
}

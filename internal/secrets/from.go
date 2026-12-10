package secrets

import (
	"context"
	"fmt"
	"os"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
)

// The places a command's secrets come --from.
const (
	FromEnv   = "env"
	FromVault = "vault"
	FromGCP   = "gcp"
)

// From is where a command loads its secrets: Kind is env, vault or gcp, and
// "" loads nothing, leaving the environment as it is.
type From struct {
	Kind string
	// Vault is read for vault; its Token defaults to $VAULT_TOKEN, and
	// without one it logs in with the CI's OIDC token for Audience.
	Vault    Vault
	Audience string
	// GCP is read for gcp.
	GCP GCP
}

// Source is f's source and how messages name it; nil for Kind "".
func (f From) Source(c ci.Context) (Source, string, error) {
	switch f.Kind {
	case "":
		return nil, "", nil
	case FromEnv:
		return Env{}, "the environment", nil
	case FromVault:
		v := f.Vault
		if v.Token == "" {
			v.Token = env.Get(env.VaultToken, "")
		}
		v.JWT = func(ctx context.Context) (string, error) { return c.IDToken(ctx, f.Audience) }
		return v, "Vault's " + v.Path, nil
	case FromGCP:
		return f.GCP, "Secret Manager in " + f.GCP.Project, nil
	}
	return nil, "", fmt.Errorf("secrets from %q: use %s, %s or %s", f.Kind, FromEnv, FromVault, FromGCP)
}

// Apply loads names, and each of optional that's there, from f into this
// process's environment and the CI's later steps (masked, but the Visible
// names). It returns the names loaded and where from; nothing for Kind "".
func (f From) Apply(ctx context.Context, c ci.Context, names, optional []string) (loaded []string, where string, err error) {
	src, where, err := f.Source(c)
	if src == nil || err != nil {
		return nil, where, err
	}
	values, err := Load(ctx, src, where, names, optional)
	if err != nil {
		return nil, where, err
	}
	for _, kv := range values {
		if err := os.Setenv(kv[0], kv[1]); err != nil {
			return nil, where, err
		}
		loaded = append(loaded, kv[0])
	}
	if _, err := c.SetEnv(values, Visible); err != nil {
		return nil, where, err
	}
	return loaded, where, nil
}

// Package secrets loads what a deploy needs from where a client keeps it:
// the environment, Vault, or Google's Secret Manager. Every source answers
// the same question, a value for each name, so a deploy runs the same with
// any of them, and with only environment variables and no secret store.
package secrets

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Deploy are the names a deploy reads, unless the caller names others:
// where images go, the GitOps token, Google's Workload Identity, and the
// WaaS dashboard API.
var Deploy = []string{
	"ARTIFACT_REGISTRY",
	"GIT_TOKEN",
	"GKE_PROJECT",
	"WORKLOAD_SA_EMAIL",
	"WORKLOAD_IDENTITY_PROVIDER",
	"WAAS_API_KEY",
	"WAAS_API_URL",
}

// Source gives a value for each name it holds; a name it doesn't hold is
// left out, for Load to report.
type Source interface {
	Get(ctx context.Context, names []string) (map[string]string, error)
}

// Missing is names a source doesn't hold.
type Missing struct {
	From  string
	Names []string
}

func (e *Missing) Error() string {
	return fmt.Sprintf("%s has no %s", e.From, strings.Join(e.Names, ", "))
}

// Load is each of names from src, in names' order. A name src doesn't
// hold, or holds empty, is a *Missing listing them all; from names src.
func Load(ctx context.Context, src Source, from string, names []string) ([][2]string, error) {
	got, err := src.Get(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([][2]string, 0, len(names))
	var missing []string
	for _, n := range names {
		if v := got[n]; v != "" {
			out = append(out, [2]string{n, v})
		} else {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, &Missing{From: from, Names: missing}
	}
	return out, nil
}

// Env is the process environment.
type Env struct {
	// Getenv reads it; nil is os.Getenv.
	Getenv func(string) string
}

var _ Source = Env{}

func (e Env) Get(_ context.Context, names []string) (map[string]string, error) {
	get := e.Getenv
	if get == nil {
		get = os.Getenv
	}
	out := map[string]string{}
	for _, n := range names {
		if v := get(n); v != "" {
			out[n] = v
		}
	}
	return out, nil
}

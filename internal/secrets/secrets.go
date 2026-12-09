// Package secrets loads what a delivery needs from where a client keeps it:
// the environment, Vault, or Google's Secret Manager. Every source answers
// the same question, a value for each name, so a delivery runs the same with
// any of them, and with only environment variables and no secret store.
package secrets

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
)

// Deliver are the names a delivery needs, unless the caller names others: where
// images go, the GitOps token, and Google's Workload Identity.
var Deliver = []string{
	"ARTIFACT_REGISTRY",
	"GIT_TOKEN",
	"GKE_PROJECT",
	"WORKLOAD_SA_EMAIL",
	"WORKLOAD_IDENTITY_PROVIDER",
}

// Report are the names a delivery reads when they're there: where its record
// goes (the WaaS UI or an endpoint of your own), the key it signs in with,
// and where it can be seen. Recording is optional, so none of them is ever
// missing.
var Report = []string{
	"WAAS_API_URL",
	"WAAS_METRICS_URL",
	"WAAS_METRICS_LINK",
	"WAAS_API_KEY",
}

// Visible are the names whose values are addresses, not secrets: where a
// record goes and where it can be seen. They're loaded with the secrets but
// left unmasked, so the link a delivery prints and adds to the run's summary
// reads in full.
var Visible = []string{
	"WAAS_API_URL",
	"WAAS_METRICS_URL",
	"WAAS_METRICS_LINK",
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

// Load is each of names from src, in names' order, then each of optional
// that src holds. A name src doesn't hold, or holds empty, is a *Missing
// listing them all; from names src. An optional name is never missing.
func Load(ctx context.Context, src Source, from string, names, optional []string) ([][2]string, error) {
	got, err := src.Get(ctx, append(append([]string{}, names...), optional...))
	if err != nil {
		return nil, err
	}
	out := make([][2]string, 0, len(names)+len(optional))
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
	for _, n := range optional {
		if v := got[n]; v != "" && !slices.Contains(names, n) {
			out = append(out, [2]string{n, v})
		}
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

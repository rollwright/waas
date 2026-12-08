package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/rollwright/waas/internal/services"
)

// signingOutputs say how images are signed: signing_key for a key;
// signing_keyless "true", with signing_identity and signing_issuer, for
// keyless; all empty, not at all.
func signingOutputs(s *services.Signing) [][2]string {
	var key, keyless, identity, issuer string
	switch {
	case s == nil:
	case s.Key != "":
		key = s.Key
	case s.Keyless != nil:
		keyless, identity, issuer = "true", s.Keyless.Identity, s.Keyless.Issuer
	}
	return [][2]string{{"signing_key", key}, {"signing_keyless", keyless}, {"signing_identity", identity}, {"signing_issuer", issuer}}
}

// matrixOutputs are matrix's step outputs: whether it is a monorepo, its
// service, and its services, all and per environment.
func matrixOutputs(m *services.Matrix) [][2]string {
	all, _ := json.Marshal(m.All)
	outs := [][2]string{
		{"monorepo", strconv.FormatBool(m.Monorepo)},
		{"service", m.Service},
		{"all-services", string(all)},
	}
	for _, env := range sortedKeys(m.Environments) {
		list, _ := json.Marshal(m.Environments[env])
		outs = append(outs, [2]string{env + "-services", string(list)})
	}
	return outs
}

// planSummary is the plan as a small table: where the branch deploys, what,
// and how the images are signed.
func planSummary(branch string, p *services.Plan) string {
	if !p.Deploy {
		return fmt.Sprintf("## Plan\n\n`%s` deploys nowhere: no environment takes this branch.\n", branch)
	}
	names := make([]string, 0, len(p.Services))
	for _, e := range p.Services {
		names = append(names, "`"+e.Name()+"`")
	}
	promote := "none"
	if p.PromoteFrom != nil {
		promote = p.PromoteFrom.Name
	}
	signing := "not signed"
	switch {
	case p.Signing == nil:
	case p.Signing.Key != "":
		signing = "signed with a key"
	default:
		signing = "signed keyless"
	}
	rows := [][2]string{
		{"Branch", "`" + branch + "`"},
		{"Environment", p.Name},
		{"Domain", "`" + p.Domain + "`"},
		{"Build configuration", p.BuildConfiguration},
		{count(len(p.Services), "service"), strings.Join(names, ", ")},
		{"Promotes from", promote},
		{"Images", signing},
		{"Services file", "`" + sourceOf(p.Matrix) + "`"},
	}
	var b strings.Builder
	b.WriteString("## Plan\n\n| | |\n|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s |\n", r[0], r[1])
	}
	b.WriteString(gitopsSummary(p.Services))
	return b.String()
}

// gitopsSummary is where each service's image is written: the values file
// (or the directory it is found in), the service's key, and the fields.
// "" when no service deploys.
func gitopsSummary(entries services.Entries) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n### GitOps\n\n| Service | Values | Key | Writes |\n|---|---|---|---|\n")
	for _, e := range entries {
		t, ok := e["gitops"].(services.Target)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %s |\n", e.Name(), t.Path, dotted(t.Key), writes(t))
	}
	return b.String()
}

// writes says which image fields t writes: "tag", "repository and tag" or
// "full image", with the digest listed last when it writes that too.
func writes(t services.Target) string {
	var parts []string
	switch {
	case t.Ref != "":
		parts = append(parts, "full image")
	case t.Repository != "":
		parts = append(parts, "repository", "tag")
	case t.Tag != "":
		parts = append(parts, "tag")
	}
	if t.Digest != "" {
		parts = append(parts, "digest")
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// dotted is a yq path as the services file writes it:
// ."services"."api-staging" is services.api-staging.
func dotted(yq string) string {
	return strings.ReplaceAll(strings.Trim(strings.TrimPrefix(yq, "."), `"`), `"."`, ".")
}

// count is n and noun, plural unless n is 1: "1 service", "3 services".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func splitList(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func sortedKeys(m map[string]services.Entries) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func sourceOf(m *services.Matrix) string {
	if m.Source == "" {
		return "the service name"
	}
	return m.Source
}

package deploy

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/services"
)

// fromPlan sets each deploy flag not given from entry's place in the plan
// file (what waas plan prints): its values key (<name>-<domain>), its
// environment and build configuration, its project, where its image is
// written, its tests, the environment it promotes from (unless it sets
// "promote": false) and the signing. A flag given wins.
func fromPlan(fs *pflag.FlagSet, file, entry string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var p services.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("--plan %s: %w", file, err)
	}
	if !p.Deploy {
		return fmt.Errorf("--plan %s: the branch %s deploys nowhere", file, p.Branch)
	}
	var e services.Entry
	for _, s := range p.Services {
		if s.Name() == entry {
			e = s
		}
	}
	if e == nil {
		return fmt.Errorf("--plan %s: no service %q in %s", file, entry, p.Name)
	}
	text := func(key string) string { s, _ := e[key].(string); return s }
	asJSON := func(key string) string {
		v, ok := e[key]
		if !ok {
			return ""
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	key := func(name, domain string) string {
		if domain == "" {
			return name
		}
		return name + "-" + domain
	}
	set := [][2]string{
		{"service", key(entry, p.Domain)},
		{"environment", p.Name},
		{"configuration", p.BuildConfiguration},
		{"type", text("project_type")},
		{"service-type", text("service_type")},
		{"directory", text("directory")},
		{"gitops", asJSON("gitops")},
		{"tests", asJSON("tests")},
	}
	if text("project_type") == "nx" {
		nx := text("nx_project")
		if nx == "" {
			nx = entry
		}
		set = append(set, [2]string{"nx-project", nx})
	}
	if from := p.PromoteFrom; from != nil && e["promote"] != false {
		set = append(set, [2]string{"promote-from-service", key(entry, from.Domain)},
			[2]string{"promote-from-environment", from.Name}, [2]string{"promote-from-gitops", asJSON("gitops_from")})
	}
	if s := p.Signing; s != nil {
		set = append(set, [2]string{"signing-key", s.Key})
		if k := s.Keyless; k != nil && k.Enabled {
			set = append(set, [2]string{"signing-keyless", "true"},
				[2]string{"signing-identity", k.Identity}, [2]string{"signing-issuer", k.Issuer})
		}
	}
	for _, kv := range set {
		if kv[1] == "" || fs.Changed(kv[0]) {
			continue
		}
		if err := fs.Set(kv[0], kv[1]); err != nil {
			return fmt.Errorf("--plan %s: %s: %w", file, kv[0], err)
		}
	}
	return nil
}

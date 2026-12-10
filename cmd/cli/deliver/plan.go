package deliver

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/services"
)

// fromPlan sets each delivery flag not given from the service named entry in the plan
// file (what waas plan prints): its values key (<name>-<domain>), its
// environment and build configuration, its project, Dockerfile and stage, where its image is
// written, its tests, the environment it promotes from (unless it sets
// "promote": false), the signing, and, when an online plan checked its
// pushes, no preflight. A flag given wins.
func fromPlan(fs *pflag.FlagSet, file, entry string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var p services.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("--plan %s: %w", file, err)
	}
	// The GitOps repository's waas.yaml, as the plan read it.
	if err := p.Config.Apply(fs); err != nil {
		return fmt.Errorf("--plan %s: %w", file, err)
	}
	if !p.Deliver {
		return fmt.Errorf("--plan %s: the branch %s delivers nowhere", file, p.Branch)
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
	asJSON := func(key string) string {
		v, ok := e[key]
		if !ok {
			return ""
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	set := [][2]string{
		{"deliver-as", e.DeliveryName()},
		{"environment", p.Name},
		{"configuration", p.BuildConfiguration},
		{"type", e.Project().Type},
		{"project-version", e.Project().Version},
		{"project-image", e.Project().Image},
		{"service-type", e.Text("service_type")},
		{"directory", e.Text("directory")},
		{"dockerfile", e.Text("dockerfile")},
		{"docker-target", e.Text("docker_target")},
		{"gitops", asJSON("gitops")},
		{"tests", asJSON("tests")},
	}
	if e.Project().Type == "nx" {
		nx := e.Text("nx_project")
		if nx == "" {
			nx = entry
		}
		set = append(set, [2]string{"nx-project", nx})
	}
	if from := p.PromoteFrom; from != nil && e.Promotes() {
		set = append(set, [2]string{"promote-from-service", e.DeliveryNameFrom()},
			[2]string{"promote-from-environment", from.Name}, [2]string{"promote-from-gitops", asJSON("gitops_from")})
	}
	if s := p.Signing; s != nil {
		set = append(set, [2]string{"signing-key", s.Key})
		if k := s.Keyless; k != nil && k.Enabled {
			set = append(set, [2]string{"signing-keyless", "true"},
				[2]string{"signing-identity", k.Identity}, [2]string{"signing-issuer", k.Issuer})
		}
	}
	if c := e.Change(); c.Action != "" {
		b, _ := json.Marshal(c)
		set = append(set, [2]string{"planned", string(b)}, [2]string{"tag", p.Tag})
	}
	if e.Preflighted() {
		set = append(set, [2]string{"preflight", "false"})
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

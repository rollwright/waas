// Package pipeline writes a CI's pipeline for a plan: one delivery job per
// service that changes, then one notice.
package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/services"
)

// GitLab is p's GitLab child pipeline: a job per service, "deliver <name>",
// extending .waas-deliver with WAAS_PLAN_SERVICE set to the service's name, then
// "notify", extending .waas-notify, with each delivery's artifacts and
// WAAS_EXPECT, the services' values keys. includes are the files defining
// those two jobs, each a URL or a GitLab include entry as JSON. A plan that
// delivers nothing is a single job saying so. Every value is written as a JSON
// string, which YAML reads as written.
func GitLab(p services.Plan, includes []string) (string, error) {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	var b strings.Builder
	b.WriteString("# The deliveries of a plan, one job per service: written by waas plan --gitlab-pipeline.\n")
	if !p.Deliver || len(p.Work()) == 0 {
		why := "no environment takes the branch " + p.Branch
		switch {
		case p.Deliver && len(p.Services) == 0:
			why = "no service delivers to " + p.Name
		case p.Deliver:
			why = "no changes: " + p.Unchanged()
		}
		fmt.Fprintf(&b, "nothing to deliver:\n  script:\n    - echo %s\n", q(why))
		return b.String(), nil
	}
	if len(includes) == 0 {
		if inc := env.Get(env.GitLabInclude, ""); inc != "" {
			includes = []string{inc}
		}
	}
	if len(includes) == 0 {
		return "", fmt.Errorf("a GitLab pipeline needs the files defining .waas-deliver and .waas-notify to include: --gitlab-include, gitlab.include in waas.yaml, or $%s", env.GitLabInclude)
	}
	b.WriteString("include:\n")
	for _, inc := range includes {
		if strings.HasPrefix(strings.TrimSpace(inc), "{") {
			var entry map[string]any
			if err := json.Unmarshal([]byte(inc), &entry); err != nil {
				return "", fmt.Errorf("--gitlab-include %s: %w", inc, err)
			}
			fmt.Fprintf(&b, "  - %s\n", inc)
			continue
		}
		fmt.Fprintf(&b, "  - remote: %s\n", q(inc))
	}
	b.WriteString("stages: [deliver, notify]\n")
	var jobs, keys []string
	for _, e := range p.Work() {
		name := e.Name()
		job := "deliver " + name
		jobs = append(jobs, job)
		keys = append(keys, e.DeliveryName())
		fmt.Fprintf(&b, "%s:\n  extends: .waas-deliver\n  variables:\n    WAAS_PLAN_SERVICE: %s\n", q(job), q(name))
	}
	b.WriteString("notify:\n  extends: .waas-notify\n  needs:\n")
	for _, j := range jobs {
		fmt.Fprintf(&b, "    - job: %s\n      artifacts: true\n", q(j))
	}
	fmt.Fprintf(&b, "  variables:\n    WAAS_EXPECT: %s\n", q(strings.Join(keys, ",")))
	return b.String(), nil
}

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/services"
)

func pipelineCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pipeline",
		Short: "write a CI's pipeline for a plan: one delivery job per service",
	}
	cmd.AddCommand(gitlabPipelineCmd())
	return cmd
}

func gitlabPipelineCmd() *cobra.Command {
	var planFile string
	var includes []string
	cmd := &cobra.Command{
		Use:   "gitlab",
		Short: "a GitLab child pipeline delivering a plan",
		Long: `Prints a GitLab child pipeline for the plan file --plan (waas plan's output):
a job per service, "deliver <name>", extending .waas-deliver with WAAS_ENTRY set
to the service's name, then "notify", extending .waas-notify, with each
delivery's artifacts and WAAS_EXPECT, the services' values keys. --include
names the files defining those two jobs (WaaS's gitlab/deliver.yml, or yours),
each a URL or a GitLab include entry as JSON. A plan that delivers nothing
is a single job saying so.`,
		Example: `  waas pipeline gitlab --plan plan.json --include https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/deliver.yml > deliveries.yml`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := os.ReadFile(planFile)
			if err != nil {
				return err
			}
			var p services.Plan
			if err := json.Unmarshal(raw, &p); err != nil {
				return fmt.Errorf("--plan %s: %w", planFile, err)
			}
			out, err := gitlabPipeline(p, includes)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}
	cmd.Flags().StringVar(&planFile, "plan", "", "the plan file, as waas plan prints it")
	cmd.Flags().StringArrayVar(&includes, "include", nil, "a file defining .waas-deliver and .waas-notify: a URL, or a GitLab include entry as JSON; repeat for more")
	_ = cmd.MarkFlagRequired("plan")
	return cmd
}

// gitlabPipeline is p's child pipeline. Every value is written as a JSON
// string, which YAML reads as written.
func gitlabPipeline(p services.Plan, includes []string) (string, error) {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	var b strings.Builder
	b.WriteString("# The deliveries of a plan, one job per service: written by waas pipeline gitlab.\n")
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
		return "", errors.New("pipeline gitlab: --include, the file defining .waas-deliver and .waas-notify")
	}
	b.WriteString("include:\n")
	for _, inc := range includes {
		if strings.HasPrefix(strings.TrimSpace(inc), "{") {
			var entry map[string]any
			if err := json.Unmarshal([]byte(inc), &entry); err != nil {
				return "", fmt.Errorf("--include %s: %w", inc, err)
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
		fmt.Fprintf(&b, "%s:\n  extends: .waas-deliver\n  variables:\n    WAAS_ENTRY: %s\n", q(job), q(name))
	}
	b.WriteString("notify:\n  extends: .waas-notify\n  needs:\n")
	for _, j := range jobs {
		fmt.Fprintf(&b, "    - job: %s\n      artifacts: true\n", q(j))
	}
	fmt.Fprintf(&b, "  variables:\n    WAAS_EXPECT: %s\n", q(strings.Join(keys, ",")))
	return b.String(), nil
}

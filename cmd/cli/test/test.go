// Package test is the waas test command: it runs a service's tests for one
// phase.
package test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/tests"
)

// Command is waas test. getCI is the CI it reports to, known once it runs.
func Command(getCI func() ci.Context) *cobra.Command {
	var r services.Request
	var o tests.Options
	var phase, list string
	cmd := &cobra.Command{
		Use:   "test",
		Short: "run a service's tests for one phase",
		Long: `Runs a service's tests for one phase, pre_build or post_build, in order.

The tests come from --tests, a plan entry's "tests" as JSON (as a workflow
passes them), or else from the services file, for --service, read as plan
reads it. Every path the tests name, whatever their phase, is checked under
--root before any test runs.`,
		Example: `  waas test --phase pre_build -f services --service api
  waas test --phase post_build --tests "$TESTS" --image registry/api:build-1`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			o.Phase = services.Phase(phase)
			if !slices.Contains(services.Phases, o.Phase) {
				return fmt.Errorf("test: --phase is %s or %s", services.PreBuild, services.PostBuild)
			}
			if !cmd.Flags().Changed("tests") {
				cmdutil.Fill(&r, getCI())
			}
			all, err := testsFor(cmd.Flags().Changed("tests"), list, r)
			if err != nil {
				return err
			}
			if o.Service == "" {
				o.Service = r.Service
			}
			if err := tests.Check(o.Root, all); err != nil {
				return err
			}
			o.Out = cmd.OutOrStdout()
			return Run(cmd.Context(), getCI(), all, o)
		},
	}
	cmdutil.RequestFlags(cmd.Flags(), &r)
	f := cmd.Flags()
	f.StringVar(&phase, "phase", "", "the phase to run: pre_build or post_build")
	f.StringVar(&list, "tests", "", `the tests as JSON, a plan entry's "tests"; set, the services file is not read`)
	f.StringVar(&o.Root, "root", ".", "the repository's root: test paths start there")
	f.StringVar(&o.Image, "image", "", "the built image: loaded into jig's cluster, and WAAS_IMAGE for every test")
	f.StringVar(&o.Jig, "jig", "jig", "the jig binary")
	_ = cmd.MarkFlagRequired("phase")
	return cmd
}

// Run runs all's tests for o.Phase, and adds how they went to c's summary.
// The paths are checked already (tests.Check).
func Run(ctx context.Context, c ci.Context, all []services.Test, o tests.Options) error {
	results, runErr := tests.Run(ctx, all, o)
	if len(results) == 0 && o.Out != nil {
		fmt.Fprintf(o.Out, "no %s tests\n", o.Phase)
	}
	if err := c.Summary(testSummary(o.Phase, results)); err != nil {
		return err
	}
	return runErr
}

// testsFor are the tests to run: fromFlag's list, else the --service
// entry's, read from the services file the way plan reads it.
func testsFor(fromFlag bool, list string, r services.Request) ([]services.Test, error) {
	if fromFlag {
		return services.ParseTests(list)
	}
	if r.Service == "" {
		return nil, fmt.Errorf("test: --tests, or --service with -f")
	}
	if err := cmdutil.CheckRequest("test", r); err != nil {
		return nil, err
	}
	m, err := services.Resolve(r)
	if err != nil {
		return nil, err
	}
	for _, e := range m.All {
		if e.Name() == r.Service {
			return services.TestsOf(e), nil
		}
	}
	names := make([]string, 0, len(m.All))
	for _, e := range m.All {
		names = append(names, e.Name())
	}
	return nil, fmt.Errorf("test: no service named %q in %s (it has: %s)", r.Service, cmdutil.SourceOf(m), strings.Join(names, ", "))
}

// testSummary is how phase's tests went, a row each; "" when none ran.
func testSummary(phase services.Phase, results []tests.Result) string {
	if len(results) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Tests: %s\n\n| Test | Result | Time | Runs |\n|---|---|---|---|\n", phase)
	for _, r := range results {
		result := "✅ passed"
		switch {
		case r.Allowed():
			result = "⚠️ failed, continued"
		case r.Failed():
			result = "❌ failed"
		}
		runs := r.Test.Run
		if r.Test.Jig != "" {
			runs = "jig " + r.Test.Jig
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | `%s` |\n", r.Test.Name, result, r.Duration.Round(time.Second), strings.ReplaceAll(runs, "|", `\|`))
	}
	return b.String()
}

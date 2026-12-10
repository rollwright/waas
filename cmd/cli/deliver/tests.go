package deliver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/tests"
)

// runTests runs all's tests for o.Phase, and adds how they went to c's summary.
// The paths are checked already (tests.Check).
func runTests(ctx context.Context, c ci.Context, all []services.Test, o tests.Options) error {
	results, runErr := tests.Run(ctx, all, o)
	if len(results) == 0 && o.Out != nil {
		fmt.Fprintf(o.Out, "no %s tests\n", o.Phase)
	}
	if err := c.Summary(testSummary(o.Phase, results)); err != nil {
		return err
	}
	return runErr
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

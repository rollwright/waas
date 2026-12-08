// Package tests runs a service's tests (services.Test) for one phase: a
// shell command, or a jig file run with jig. The image a post_build test
// checks is loaded into jig's cluster with -s, and given to every test as
// WAAS_IMAGE.
package tests

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/services"
)

// Command is what a test runs: Args, in Dir, with Env added to the
// process's environment.
type Command struct {
	Args []string
	Dir  string
	Env  []string
}

// String is the command as a shell would read it.
func (c Command) String() string { return strings.Join(c.Args, " ") }

// Exec runs c, writing its output to out; a non-zero exit is an error.
type Exec func(ctx context.Context, c Command, out io.Writer) error

// Options say what to run and where.
type Options struct {
	// Root is the repository's root: test paths start there.
	Root string
	// Phase is the phase to run.
	Phase services.Phase
	// Service names the service, for WAAS_SERVICE.
	Service string
	// Image is the built image, for post_build tests; "" for none.
	Image string
	// Jig is the jig binary; "" is "jig" on PATH.
	Jig string
	// Exec runs each command; nil runs it as a process.
	Exec Exec
	// Out gets each test's output.
	Out io.Writer
}

// Result is how one test went.
type Result struct {
	Test     services.Test
	Command  Command
	Duration time.Duration
	// Err is the failure; nil, it passed.
	Err error
}

// Failed reports whether the test failed.
func (r Result) Failed() bool { return r.Err != nil }

// Allowed reports whether the test failed but continues on error.
func (r Result) Allowed() bool { return r.Err != nil && r.Test.ContinueOnError }

// CommandFor is what t runs under o.
func CommandFor(t services.Test, o Options) Command {
	root := o.Root
	if root == "" {
		root = "."
	}
	c := Command{Dir: filepath.Join(root, t.Directory), Env: []string{
		"WAAS_TEST=" + t.Name,
		"WAAS_PHASE=" + string(t.Phase),
	}}
	if o.Service != "" {
		c.Env = append(c.Env, "WAAS_SERVICE="+o.Service)
	}
	if o.Image != "" {
		c.Env = append(c.Env, "WAAS_IMAGE="+o.Image)
	}
	if t.Run != "" {
		c.Args = []string{"sh", "-c", t.Run}
		return c
	}
	jig := o.Jig
	if jig == "" {
		jig = "jig"
	}
	file, err := filepath.Abs(filepath.Join(root, t.Jig))
	if err != nil {
		file = filepath.Join(root, t.Jig)
	}
	c.Args = []string{jig, "run", file}
	if o.Image != "" {
		c.Args = append(c.Args, "-s", o.Image)
	}
	return c
}

// Check finds every path tests name under root, whatever their phase, so a
// missing post_build file fails before anything is built. The error lists
// each one missing.
func Check(root string, tests []services.Test) error {
	var missing []string
	for _, t := range tests {
		if t.Directory != "" {
			if info, err := os.Stat(filepath.Join(root, t.Directory)); err != nil || !info.IsDir() {
				missing = append(missing, fmt.Sprintf("test %s: directory %s is not in the repository", t.Name, t.Directory))
			}
		}
		if t.Jig != "" {
			if info, err := os.Stat(filepath.Join(root, t.Jig)); err != nil || info.IsDir() {
				missing = append(missing, fmt.Sprintf("test %s: jig file %s is not in the repository", t.Name, t.Jig))
			}
		}
	}
	if len(missing) > 0 {
		return errors.New(strings.Join(missing, "\n"))
	}
	return nil
}

// Of are the tests of phase, in order.
func Of(tests []services.Test, phase services.Phase) []services.Test {
	var out []services.Test
	for _, t := range tests {
		if t.Phase == phase {
			out = append(out, t)
		}
	}
	return out
}

// Run runs o.Phase's tests in order, every one even after a failure, and
// returns how each went. The error is non-nil when one failed that does not
// continue on error, or ctx ended.
func Run(ctx context.Context, tests []services.Test, o Options) ([]Result, error) {
	run := o.Exec
	if run == nil {
		run = execute
	}
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	var results []Result
	var failed []string
	for _, t := range Of(tests, o.Phase) {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		c := CommandFor(t, o)
		fmt.Fprintf(out, "▶ %s (%s): %s\n", t.Name, t.Phase, c)
		start := time.Now()
		err := run(ctx, c, out)
		r := Result{Test: t, Command: c, Duration: time.Since(start), Err: err}
		results = append(results, r)
		switch {
		case !r.Failed():
			fmt.Fprintf(out, "✅ %s passed (%s)\n", t.Name, r.Duration.Round(time.Millisecond))
		case r.Allowed():
			fmt.Fprintf(out, "⚠️ %s failed, continuing on error: %v\n", t.Name, err)
		default:
			fmt.Fprintf(out, "❌ %s failed: %v\n", t.Name, err)
			failed = append(failed, t.Name)
		}
	}
	if len(failed) > 0 {
		return results, fmt.Errorf("%s tests failed: %s", o.Phase, strings.Join(failed, ", "))
	}
	return results, nil
}

// execute runs c as a process.
func execute(ctx context.Context, c Command, out io.Writer) error {
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

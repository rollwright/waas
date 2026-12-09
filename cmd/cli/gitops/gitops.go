// Package gitops is the waas gitops command: it finds, reads and writes
// where a service's image is in a checkout of the GitOps repository, one
// file per subcommand. Each takes the CI it reports to as a func, since the
// CI is known only once the command runs.
package gitops

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/ci"
	dl "github.com/rollwright/waas/internal/deliver"
	"github.com/rollwright/waas/internal/gitops"
)

// Command is waas gitops: clone, target, find, get, confirm and write. getCI
// is the CI the commands report to.
func Command(getCI func() ci.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gitops",
		Short: "clone the GitOps repository; find, read and write a service's image in it",
		Long: `Finds, reads and writes where a service's image is in a checkout of the GitOps
repository. A write changes only the fields it writes: comments, quoting,
order and blank lines stay as they are.`,
	}
	cmd.AddCommand(CloneCmd(getCI), TargetCmd(getCI), FindCmd(getCI), GetCmd(getCI), ConfirmCmd(getCI), WriteCmd(getCI))
	return cmd
}

// Where is the flags saying where a service's image is: the GitOps
// checkout, and the target in it.
type Where struct {
	dir, target, service, environment string
}

// Flags adds --dir, --target, --service and --environment to fs.
func (w *Where) Flags(fs *pflag.FlagSet) {
	fs.StringVar(&w.dir, "dir", ".", "the checkout of the GitOps repository")
	fs.StringVar(&w.target, "target", "", `where the image is written, as JSON, the "gitops" waas plan gives the service (empty: the tag at services.<service>.tag under environment/<environment>)`)
	fs.StringVar(&w.service, "service", "", "the service's values key, such as api-staging, for the default target")
	fs.StringVar(&w.environment, "environment", "", "the environment, for the default target and the commit message")
}

// Resolve is the checked target: --target, else the default.
func (w *Where) Resolve() (gitops.Target, gitops.Paths, error) {
	var t gitops.Target
	if w.target == "" || w.target == "null" {
		var err error
		if t, err = gitops.DefaultTarget(w.service, w.environment); err != nil {
			return t, gitops.Paths{}, fmt.Errorf("the default target: %w", err)
		}
	} else {
		dec := json.NewDecoder(strings.NewReader(w.target))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&t); err != nil {
			return t, gitops.Paths{}, fmt.Errorf("--target is not a target: %w", err)
		}
	}
	p, err := gitops.Check(t)
	return t, p, err
}

// Find resolves the target and finds and reads its values file.
func (w *Where) Find() (gitops.Target, gitops.Paths, string, *gitops.Doc, error) {
	t, _, err := w.Resolve()
	if err != nil {
		return t, gitops.Paths{}, "", nil, err
	}
	p, file, doc, err := gitops.Open(w.dir, t)
	return t, p, file, doc, err
}

func targetOutputs(t gitops.Target) [][2]string {
	return [][2]string{{"path", t.Path}, {"key", t.Key}, {"tag", t.Tag}, {"repository", t.Repository}, {"ref", t.Ref}, {"digest", t.Digest}}
}

// found says whether find's err leaves a file to go on with. Not finding
// one is an error when mustExist, else reported and not an error.
func found(err error, mustExist bool, cmd *cobra.Command) (bool, error) {
	var nf *gitops.NotFound
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &nf) && !mustExist:
		fmt.Fprintln(cmd.OutOrStdout(), "ℹ️", err)
		return false, nil
	}
	return false, err
}

// deliver is what confirm and write report.
type deliver struct {
	image        gitops.Image
	dashboardURL string
	result       string
}

func (d *deliver) flags(fs *pflag.FlagSet) {
	fs.StringVar(&d.image.Tag, "image-tag", "", "the image's tag")
	fs.StringVar(&d.image.Repository, "image-repository", "", "the image without its tag, registry/name; needed where the target writes the repository or the full image")
	fs.StringVar(&d.dashboardURL, "dashboard-url", "", "a link to the delivery for the summary; {environment} and {app} (the values file's name) are filled in")
}

// deliverSummary is the delivery's summary.
func deliverSummary(c ci.Context, w Where, d deliver, file, image, result string) string {
	return dl.Summary(dl.Row{Service: w.service, Environment: w.environment, Image: image, Commit: c.Commit(),
		Result: result, File: file, DashboardURL: d.dashboardURL})
}

// Package gitops is the waas gitops command: it finds, reads and writes
// where a service's image is in a checkout of the GitOps repository, one
// file per subcommand. Each takes the CI it reports to as a func, since the
// CI is known only once the command runs.
package gitops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/gitops"
)

// Command is waas gitops: target, find, get, confirm and write. getCI is the
// CI the commands report to.
func Command(getCI func() ci.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gitops",
		Short: "find, read and write a service's image in the GitOps repository",
		Long: `Finds, reads and writes where a service's image is in a checkout of the GitOps
repository. A write changes only the fields it writes: comments, quoting,
order and blank lines stay as they are.`,
	}
	cmd.AddCommand(TargetCmd(getCI), FindCmd(getCI), GetCmd(getCI), ConfirmCmd(getCI), WriteCmd(getCI))
	return cmd
}

// where is the flags saying where a service's image is: the GitOps
// checkout, and the target in it.
type where struct {
	dir, target, service, environment string
}

func (w *where) flags(fs *pflag.FlagSet) {
	fs.StringVar(&w.dir, "dir", ".", "the checkout of the GitOps repository")
	fs.StringVar(&w.target, "target", "", `where the image is written, as JSON, the "gitops" waas plan gives the service (empty: the tag at services.<service>.tag under environment/<environment>)`)
	fs.StringVar(&w.service, "service", "", "the service's values key, such as api-staging, for the default target")
	fs.StringVar(&w.environment, "environment", "", "the environment, for the default target and the commit message")
}

// resolve is the checked target: --target, else the default.
func (w *where) resolve() (gitops.Target, gitops.Paths, error) {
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

// find resolves the target and finds and reads its values file.
func (w *where) find() (gitops.Target, gitops.Paths, string, *gitops.Doc, error) {
	t, p, err := w.resolve()
	if err != nil {
		return t, p, "", nil, err
	}
	file, err := gitops.Find(w.dir, t.Path, p.Key)
	if err != nil {
		return t, p, "", nil, err
	}
	raw, err := os.ReadFile(filepath.Join(w.dir, file))
	if err != nil {
		return t, p, file, nil, err
	}
	doc, err := gitops.Parse(raw)
	if err != nil {
		return t, p, file, nil, fmt.Errorf("%s: %w", file, err)
	}
	return t, p, file, doc, nil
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

// deploy is what confirm and write report.
type deploy struct {
	image        gitops.Image
	dashboardURL string
	result       string
}

func (d *deploy) flags(fs *pflag.FlagSet) {
	fs.StringVar(&d.image.Tag, "image-tag", "", "the image's tag")
	fs.StringVar(&d.image.Repository, "image-repository", "", "the image without its tag, registry/name; needed where the target writes the repository or the full image")
	fs.StringVar(&d.dashboardURL, "dashboard-url", "", "a link to the deployment for the summary; {environment} and {app} (the values file's name) are filled in")
}

// deploySummary is the deployment as a small table, with a link to it when
// there is a dashboard.
func deploySummary(c ci.Context, w where, d deploy, file, image, result string) string {
	commit := c.Commit()
	if len(commit) > 7 {
		commit = commit[:7]
	}
	var b strings.Builder
	b.WriteString("## Deploy\n\n| | |\n|---|---|\n")
	for _, row := range [][2]string{
		{"Service", "`" + w.service + "`"},
		{"Environment", w.environment},
		{"Image", "`" + image + "`"},
		{"Commit", "`" + commit + "`"},
		{"Result", result},
		{"GitOps", "`" + file + "`"},
	} {
		fmt.Fprintf(&b, "| %s | %s |\n", row[0], row[1])
	}
	if d.dashboardURL != "" {
		app := strings.TrimSuffix(strings.TrimSuffix(path.Base(file), ".yaml"), ".yml")
		url := strings.NewReplacer("{environment}", w.environment, "{app}", app).Replace(d.dashboardURL)
		fmt.Fprintf(&b, "\n[View the deployment](%s)\n", url)
	}
	return b.String()
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

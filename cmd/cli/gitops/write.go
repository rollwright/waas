package gitops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/registry"
)

// WriteCmd is waas gitops write.
func WriteCmd(getCI func() ci.Context) *cobra.Command {
	var w Where
	var d deliver
	var commit, push bool
	var ref, message string
	var attempts int
	var author gitops.Author
	cmd := &cobra.Command{
		Use:   "write",
		Short: "write the image into the values, and commit and push it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			_, p, file, doc, err := w.Find()
			if err != nil {
				return err
			}
			if p.Digest != nil && d.image.Digest == "" {
				if d.image.Repository == "" {
					return errors.New("the target writes the digest: give --image-digest or --image-repository")
				}
				if d.image.Digest, err = (registry.Remote{}).Digest(ctx, d.image.Ref()); err != nil {
					return err
				}
			}
			if err := gitops.Write(doc, p, d.image); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if err := os.WriteFile(filepath.Join(w.dir, file), doc.Bytes(), 0o644); err != nil {
				return err
			}
			shown := d.image.Shown(p)
			changed := true
			if commit || push {
				if message == "" {
					message = fmt.Sprintf("%s: Update %s to %s", w.environment, w.service, d.image.Tag)
				}
				g := gitops.Git{Dir: w.dir, Author: author}
				if changed, err = g.Commit(ctx, file, message); err != nil {
					return err
				}
				if changed && push {
					if err := g.Push(ctx, ref, attempts); err != nil {
						return err
					}
					fmt.Fprintf(cmd.OutOrStdout(), "✅ Pushed %s to %s\n", shown, ref)
				}
			}
			if !changed {
				fmt.Fprintf(cmd.OutOrStdout(), "✅ No changes: %s already holds %s\n", file, shown)
			}
			if err := getCI().Output([2]string{"image", shown}, [2]string{"no-changes", strconv.FormatBool(!changed)}, [2]string{"file", file}); err != nil {
				return err
			}
			result := d.result
			if !changed {
				result = "unchanged, the tag is already set"
			}
			return getCI().Summary(deliverSummary(getCI(), w, d, file, shown, result))
		},
	}
	w.Flags(cmd.Flags())
	d.flags(cmd.Flags())
	f := cmd.Flags()
	f.StringVar(&d.image.Digest, "image-digest", "", "the image's digest, sha256:… or name@sha256:…; empty, where the target writes it: looked up in the registry")
	f.StringVar(&d.result, "result", "delivered", "what happened, for the summary (such as built and signed)")
	f.BoolVar(&commit, "commit", false, "commit the values file")
	f.BoolVar(&push, "push", false, "commit and push, rebasing on what others pushed")
	f.StringVar(&ref, "git-ref", "main", "the GitOps branch pushed to")
	f.IntVar(&attempts, "attempts", 3, "how many times to try the push")
	f.StringVar(&message, "message", "", "the commit message (default: <environment>: Update <service> to <tag>)")
	f.StringVar(&author.Name, "author-name", "waas", "the commit's author")
	f.StringVar(&author.Email, "author-email", "waas@users.noreply.github.com", "the commit author's email")
	return cmd
}

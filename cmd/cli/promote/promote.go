// Package promote is the waas promote command: whether an environment takes
// the image the one before it runs, instead of building its own.
package promote

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/cmd/cli/cmdutil"
	"github.com/rollwright/waas/cmd/cli/gitops"
	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
	igitops "github.com/rollwright/waas/internal/gitops"
	"github.com/rollwright/waas/internal/promote"
	"github.com/rollwright/waas/internal/source"
)

// Command is waas promote. getCI is the CI it reports to, known once it
// runs.
func Command(getCI func() ci.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "promote",
		Short: "promote the image another environment runs, when it is this code",
	}
	cmd.AddCommand(DecideCmd(getCI))
	return cmd
}

// DecideCmd is waas promote decide.
func DecideCmd(getCI func() ci.Context) *cobra.Command {
	var w gitops.Where
	var repository, commit, compare, slug, token, api string
	cmd := &cobra.Command{
		Use:   "decide",
		Short: "whether the source environment's image is this code",
		Long: `Reads the image the source environment runs from its values (--dir, --target,
--service and --environment name the source), and says whether to promote it:
its tag names a commit (build-<run>-sha-<commit>), and no file differs between
that commit and the one being delivered. Anything else, a values file not found
included, builds instead.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := getCI()
			if commit == "" {
				commit = c.Commit()
			}
			cmp, err := Comparer(c, compare, slug, token, api)
			if err != nil {
				return err
			}
			// Promotion is a shortcut: whatever keeps it from deciding (the
			// source not in the values, or its image unreadable) builds, and
			// says why. Only a bad target fails, as it fails the build too.
			if _, _, err := w.Resolve(); err != nil {
				return err
			}
			d := promote.Decision{Repository: repository}
			_, p, file, doc, err := w.Find()
			var nf *igitops.NotFound
			switch {
			case errors.As(err, &nf):
				d.Reason = nf.Error() + ": building"
			case err != nil:
				d.Reason = fmt.Sprintf("reading the source values: %v: building", err)
			default:
				img, err := igitops.Read(doc, p)
				if err != nil {
					d.Reason = fmt.Sprintf("%s: %v: building", file, err)
					break
				}
				if img.Repository == "" {
					img.Repository = repository
				}
				d = promote.Decide(cmd.Context(), img.Repository, img.Tag, commit, cmp)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "ℹ️", d.Reason)
			if err := c.Output(
				[2]string{"promote", strconv.FormatBool(d.Promote)},
				[2]string{"tag", d.Tag},
				[2]string{"repository", d.Repository},
				[2]string{"reason", d.Reason},
			); err != nil {
				return err
			}
			return cmdutil.PrintJSON(cmd.OutOrStdout(), d)
		},
	}
	w.Flags(cmd.Flags())
	f := cmd.Flags()
	f.StringVar(&repository, "default-repository", "", "the source image's repository when its values don't say, registry/name")
	f.StringVar(&commit, "commit", "", "the commit being delivered (default: the CI's)")
	f.StringVar(&compare, "compare", "", "how commits are compared: github (its API) or git (this checkout) (default: github inside GitHub Actions, else git)")
	f.StringVar(&slug, "slug", "", "the repository compared, owner/name (default: the CI's)")
	f.StringVar(&token, "token", env.Get(env.GitHubToken, ""), "a token reading the repository, for --compare github (default: $WAAS_GITHUB_TOKEN)")
	f.StringVar(&api, "api", "", "GitHub's API address (default: https://api.github.com)")
	return cmd
}

// Comparer is how commits are compared: how is github (its API, with token)
// or git (this checkout); "" is github inside GitHub Actions, else git.
// slug "" is the CI's repository.
func Comparer(c ci.Context, how, slug, token, api string) (source.Compare, error) {
	if how == "" {
		how = "git"
		if c.Name() == ci.GitHubName {
			how = "github"
		}
	}
	switch how {
	case "github":
		if slug == "" {
			slug = c.Slug()
		}
		return source.GitHub{Repository: slug, Token: token, API: api}, nil
	case "git":
		return source.Git{Dir: "."}, nil
	}
	return nil, fmt.Errorf("--compare %q: use github or git", how)
}

package gitops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/command"
)

// Git runs git in a checkout of the GitOps repository.
type Git struct {
	// Dir is the checkout.
	Dir string
	// Author is who commits, and who rebases a commit when pushing: every
	// git call gets it, so no git configuration is needed.
	Author Author
	// Wait is the pause before another push; 0 is 5 seconds.
	Wait time.Duration
}

// git runs git with args in g.Dir, as g.Author; a non-zero exit is an error
// with git's output.
func (g Git) git(ctx context.Context, args ...string) (string, error) {
	r, err := command.Run(ctx, command.Command{
		Args: append([]string{"git"}, args...),
		Dir:  g.Dir,
		Env: map[string]string{
			"GIT_AUTHOR_NAME": g.Author.Name, "GIT_AUTHOR_EMAIL": g.Author.Email,
			"GIT_COMMITTER_NAME": g.Author.Name, "GIT_COMMITTER_EMAIL": g.Author.Email,
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(r.Output), r.Err()
}

// Author is who a commit is by.
type Author struct{ Name, Email string }

// Commit commits file with message, by g.Author. changed is false, and
// nothing is committed, when file is as the last commit has it.
func (g Git) Commit(ctx context.Context, file, message string) (changed bool, err error) {
	if _, err := g.git(ctx, "add", "--", file); err != nil {
		return false, err
	}
	if _, err := g.git(ctx, "diff", "--staged", "--quiet"); err == nil {
		return false, nil
	}
	if _, err := g.git(ctx, "commit", "-m", message); err != nil {
		return false, err
	}
	return true, nil
}

// Push pushes to ref on origin, rebasing on what others pushed first; it
// tries up to attempts times. A rebase that conflicts is not retried: two
// runs wrote the same field.
func (g Git) Push(ctx context.Context, ref string, attempts int) error {
	if attempts < 1 {
		attempts = 1
	}
	wait := g.Wait
	if wait == 0 {
		wait = 5 * time.Second
	}
	var last error
	for i := 1; i <= attempts; i++ {
		if _, err := g.git(ctx, "pull", "--rebase", "origin", ref); err != nil {
			_, _ = g.git(ctx, "rebase", "--abort")
			return fmt.Errorf("rebasing on origin/%s: %w", ref, err)
		}
		if _, last = g.git(ctx, "push", "origin", "HEAD:"+ref); last == nil {
			return nil
		}
		if i < attempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
	}
	return errors.Join(fmt.Errorf("pushing to origin/%s failed %d times", ref, attempts), last)
}

// CanPush checks that the checkout's credentials may push to origin,
// pushing nothing. The dry run names a branch that doesn't exist, so a
// checkout behind origin (someone pushed meanwhile) is no false alarm:
// what is asked is the right to write.
func (g Git) CanPush(ctx context.Context) error {
	if _, err := g.git(ctx, "push", "--dry-run", "origin", "HEAD:refs/heads/waas-preflight"); err != nil {
		return fmt.Errorf("can't push to origin: %w", err)
	}
	return nil
}

package gitops

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// Clone clones repo's ref shallowly into dir and returns the checkout.
// repo is a git URL, or owner/name on host. With a token, git sends it as
// an HTTP header (user:token, basic), kept in the clone's own configuration
// so a later pull and push sign in too; it is never in the URL. user is
// what the host takes with a token: x-access-token for GitHub, oauth2 for
// GitLab.
func Clone(ctx context.Context, repo, host, ref, dir, user, token string) (Git, error) {
	url := RepoURL(repo, host)
	args := []string{"clone", "--quiet", "--depth", "1", "--single-branch", "--branch", ref}
	var basic string
	if token != "" {
		// --config is in force for the clone's own fetch too: given as -c as
		// well, git sends the header twice, and a host refuses that.
		basic = base64.StdEncoding.EncodeToString([]byte(user + ":" + token))
		args = append(args, "--config", "http.extraHeader=Authorization: Basic "+basic)
	}
	g := Git{Dir: filepath.Dir(dir)}
	if _, err := g.git(ctx, append(args, url, dir)...); err != nil {
		// git's message, never the header
		return Git{}, fmt.Errorf("cloning %s at %s: %w", url, ref, redact(err, token, basic))
	}
	return Git{Dir: dir}, nil
}

// Source is where a GitOps checkout comes from: Dir, one already there,
// else Repo cloned at Ref, signed in with Token (see Clone).
type Source struct {
	Dir, Repo, Host, Ref, User, Token string
	Author                            Author
}

// Checkout is s's checkout, and what removes it once done: a clone goes in
// a directory of its own, removed then; a Dir given stays.
func Checkout(ctx context.Context, s Source) (Git, func(), error) {
	if s.Dir != "" {
		return Git{Dir: s.Dir, Author: s.Author}, func() {}, nil
	}
	if s.Repo == "" {
		return Git{}, nil, errors.New("the GitOps repository: give --gitops-repo to clone, or --gitops-dir")
	}
	tmp, err := os.MkdirTemp("", "waas-gitops-")
	if err != nil {
		return Git{}, nil, err
	}
	done := func() { _ = os.RemoveAll(tmp) }
	g, err := Clone(ctx, s.Repo, s.Host, s.Ref, filepath.Join(tmp, "repo"), s.User, s.Token)
	if err != nil {
		done()
		return Git{}, nil, err
	}
	g.Author = s.Author
	return g, done, nil
}

// RepoURL is repo as a git URL: one already (a scheme, user@host:path, or
// a local path, for a GitOps repository on disk), else owner/name on host,
// https.
func RepoURL(repo, host string) string {
	if strings.Contains(repo, "://") || strings.Contains(repo, "@") || filepath.IsAbs(repo) || strings.HasPrefix(repo, ".") {
		return repo
	}
	if host == "" {
		host = "github.com"
	}
	return "https://" + host + "/" + strings.TrimSuffix(strings.Trim(repo, "/"), ".git") + ".git"
}

// redact is err with each secret taken out, should git ever echo one.
func redact(err error, secrets ...string) error {
	msg := err.Error()
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "***")
		}
	}
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

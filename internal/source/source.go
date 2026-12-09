// Package source compares two commits of a repository: how many files
// differ between them. Promotion asks it whether the image another
// environment runs was built from the code being delivered.
package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/command"
)

// Compare counts the files that differ between two commits.
type Compare interface {
	// Changed is how many files differ between from and to.
	Changed(ctx context.Context, from, to string) (int, error)
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func checkSHAs(from, to string) error {
	for _, s := range []string{from, to} {
		if !shaRE.MatchString(s) {
			return fmt.Errorf("%q is not a commit hash", s)
		}
	}
	return nil
}

// GitHub compares through GitHub's API: the repository need not be checked
// out.
type GitHub struct {
	// Repository is owner/name.
	Repository string
	// Token reads the repository; empty is anonymous (public repositories).
	Token string
	// API is the API's address; empty is https://api.github.com.
	API string
	// Client sends the request; nil is a client with a 30-second timeout.
	Client *http.Client
}

var _ Compare = GitHub{}

func (g GitHub) Changed(ctx context.Context, from, to string) (int, error) {
	if err := checkSHAs(from, to); err != nil {
		return 0, err
	}
	if strings.Count(g.Repository, "/") != 1 {
		return 0, fmt.Errorf("repository %q is not owner/name", g.Repository)
	}
	api := g.API
	if api == "" {
		api = "https://api.github.com"
	}
	u := fmt.Sprintf("%s/repos/%s/compare/%s...%s", strings.TrimSuffix(api, "/"), g.Repository, url.PathEscape(from), url.PathEscape(to))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("comparing %s with %s: %w", from, to, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("comparing %s with %s: GitHub answered %s", from, to, resp.Status)
	}
	var body struct {
		Files []json.RawMessage `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("comparing %s with %s: %w", from, to, err)
	}
	return len(body.Files), nil
}

// Git compares in a checkout, fetching a commit it lacks from origin.
type Git struct {
	// Dir is the checkout.
	Dir string
}

var _ Compare = Git{}

func (g Git) git(ctx context.Context, args ...string) (command.Result, error) {
	return command.Run(ctx, command.Command{Args: append([]string{"git"}, args...), Dir: g.Dir})
}

func (g Git) Changed(ctx context.Context, from, to string) (int, error) {
	if err := checkSHAs(from, to); err != nil {
		return 0, err
	}
	for _, sha := range []string{from, to} {
		r, err := g.git(ctx, "cat-file", "-e", sha+"^{commit}")
		if err != nil {
			return 0, err
		}
		if r.ExitCode == 0 {
			continue
		}
		r, err = g.git(ctx, "fetch", "--quiet", "--depth=1", "origin", sha)
		if err != nil {
			return 0, err
		}
		if err := r.Err(); err != nil {
			return 0, fmt.Errorf("fetching %s: %w", sha, err)
		}
	}
	r, err := g.git(ctx, "diff", "--name-only", from, to)
	if err != nil {
		return 0, err
	}
	if err := r.Err(); err != nil {
		return 0, err
	}
	out := strings.TrimSpace(r.Stdout)
	if out == "" {
		return 0, nil
	}
	return len(strings.Split(out, "\n")), nil
}

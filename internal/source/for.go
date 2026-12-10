package source

import (
	"fmt"

	"github.com/rollwright/waas/internal/ci"
)

// For is how commits are compared in c: how is github (its API, with
// token) or git (this checkout); "" is github inside GitHub Actions, else
// git. slug "" is the CI's repository.
func For(c ci.Context, how, slug, token, api string) (Compare, error) {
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
		return GitHub{Repository: slug, Token: token, API: api}, nil
	case "git":
		return Git{Dir: "."}, nil
	}
	return nil, fmt.Errorf("--compare %q: use github or git", how)
}

package services

import (
	"errors"
	"fmt"
	"path/filepath"
)

// Where the services file is read: this repository, or the GitOps
// repository (cloned with its token).
const (
	FromRepository = "repository"
	FromGitOps     = "gitops"
)

// dirOf is where the services files are: dir under base, the repository read
// from. From this repository an absolute dir is a path as it is; from the
// GitOps repository dir is a path in it.
func dirOf(from, base, dir string) (string, error) {
	if filepath.IsAbs(dir) {
		if from == FromGitOps {
			return "", fmt.Errorf("--services-dir %s: a directory in the GitOps repository, relative to its root", dir)
		}
		return dir, nil
	}
	return filepath.Join(base, dir), nil
}

// Reach is r read from dir in base, the repository from says (FromRepository
// or FromGitOps): the file and the catalog, when relative, are under it, and
// the file is the repository's name when unset. From the GitOps repository,
// base is r's Root. reachable false says base can't be read (the GitOps
// repository without a token): a polyrepo then delivers by its name alone, a
// monorepo can't.
func (r Request) Reach(from, base, dir string, reachable bool) (Request, error) {
	if r.ByName {
		return r, nil
	}
	if !reachable {
		if r.Monorepo {
			return r, errors.New("the services file is in the GitOps repository, and there is no token to read it: set GIT_TOKEN")
		}
		r.ByName = true
		return r, nil
	}
	dir, err := dirOf(from, base, dir)
	if err != nil {
		return r, err
	}
	if from == FromGitOps {
		r.Root = base
	}
	if r.File == "" {
		r.File = r.Repository
	}
	under := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}
	r.File, r.Catalog = under(r.File), under(r.Catalog)
	return r, nil
}

// shown is path as r names it: relative to Root, when set.
func (r Request) shown(path string) string {
	if r.Root == "" {
		return path
	}
	if rel, err := filepath.Rel(r.Root, path); err == nil {
		return rel
	}
	return path
}

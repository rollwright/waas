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

// Dir is where the services files are: dir under base, the repository read
// from. From this repository an absolute dir is a path as it is; from the
// GitOps repository dir is a path in it.
func Dir(from, base, dir string) (string, error) {
	if filepath.IsAbs(dir) {
		if from == FromGitOps {
			return "", fmt.Errorf("--services-dir %s: a directory in the GitOps repository, relative to its root", dir)
		}
		return dir, nil
	}
	return filepath.Join(base, dir), nil
}

// Reach is r read from dir, where its files are: the file and the catalog,
// when relative, are under dir, and the file is the repository's name when
// unset. reachable false says dir can't be read (the GitOps repository
// without a token): a polyrepo then delivers by its name alone, a monorepo
// can't.
func (r Request) Reach(dir string, reachable bool) (Request, error) {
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

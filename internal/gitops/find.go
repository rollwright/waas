// Package gitops reads and writes where a service's image is in the GitOps
// repository: it finds the values file that holds the service, says whether
// it already holds an image, and writes one, changing only the bytes of the
// fields written. Commit and push go through git.
package gitops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/rollwright/waas/internal/services"
)

// Target is where a service's image is written, as waas plan gives it.
type Target = services.Target

var nameRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// DefaultTarget is where the image goes when plan gave nothing: the tag
// alone, at services.<service>.tag, in the one file under
// environment/<environment> that holds the service.
func DefaultTarget(service, environment string) (Target, error) {
	for _, v := range []string{service, environment} {
		if !nameRE.MatchString(v) {
			return Target{}, fmt.Errorf("%q is not a plain name of letters, digits, _ and -", v)
		}
	}
	key := Path{"services", service}
	return Target{
		Path: "environment/" + environment,
		Key:  key.String(),
		Tag:  append(key, "tag").String(),
	}, nil
}

// Paths are t's checked paths: its key, and each field it writes.
type Paths struct {
	Key                          Path
	Tag, Repository, Ref, Digest Path
}

// Check checks t as a workflow passes it: a relative path inside the
// repository, yq paths, and at least one image field.
func Check(t Target) (Paths, error) {
	var p Paths
	if err := checkPath(t.Path); err != nil {
		return p, err
	}
	var err error
	if p.Key, err = ParsePath(t.Key); err != nil {
		return p, fmt.Errorf("key: %w", err)
	}
	for _, f := range []struct {
		at  string
		out *Path
	}{{t.Tag, &p.Tag}, {t.Repository, &p.Repository}, {t.Ref, &p.Ref}, {t.Digest, &p.Digest}} {
		if f.at == "" {
			continue
		}
		if *f.out, err = ParsePath(f.at); err != nil {
			return p, err
		}
	}
	if p.Tag == nil && p.Ref == nil && p.Digest == nil {
		return p, errors.New("the target writes no image field: set tag, ref or digest")
	}
	return p, nil
}

func checkPath(s string) error {
	clean := filepath.ToSlash(filepath.Clean(s))
	if s == "" || filepath.IsAbs(s) || clean == ".." || strings.HasPrefix(clean, "../") ||
		!regexp.MustCompile(`^[A-Za-z0-9_./-]+$`).MatchString(s) {
		return fmt.Errorf("values path %q is not a relative path inside the GitOps repository", s)
	}
	return nil
}

// NotFound is a key held by no values file, or by more than one, under
// a path.
type NotFound struct {
	Key     Path
	Path    string
	Matches []string
}

func (e *NotFound) Error() string {
	found := "none"
	if len(e.Matches) > 0 {
		found = strings.Join(e.Matches, ", ")
	}
	return fmt.Sprintf("%s must be in exactly one values file under %s, found %d: %s", e.Key.Dotted(), e.Path, len(e.Matches), found)
}

// Find is the values file holding key under path in the checkout dir,
// relative to dir. path names the file itself (.yaml or .yml), or a
// directory whose files are searched for key. Anything but exactly one
// match is a *NotFound.
func Find(dir, path string, key Path) (string, error) {
	var candidates []string
	if ext := filepath.Ext(path); ext == ".yaml" || ext == ".yml" {
		candidates = []string{path}
	} else {
		for _, pattern := range []string{"*.yaml", "*.yml"} {
			m, err := filepath.Glob(filepath.Join(dir, path, pattern))
			if err != nil {
				return "", err
			}
			for _, f := range m {
				rel, _ := filepath.Rel(dir, f)
				candidates = append(candidates, filepath.ToSlash(rel))
			}
		}
		slices.Sort(candidates)
	}
	var matches []string
	for _, f := range candidates {
		raw, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		doc, err := Parse(raw)
		if err != nil {
			continue
		}
		if doc.Has(key) {
			matches = append(matches, f)
		}
	}
	if len(matches) != 1 {
		return "", &NotFound{Key: key, Path: path, Matches: matches}
	}
	return matches[0], nil
}

// Open checks t, then finds, reads and parses the values file in dir that
// holds its key. A key no file holds, or several do, is a *NotFound.
func Open(dir string, t Target) (Paths, string, *Doc, error) {
	p, err := Check(t)
	if err != nil {
		return p, "", nil, err
	}
	file, err := Find(dir, t.Path, p.Key)
	if err != nil {
		return p, "", nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return p, file, nil, err
	}
	doc, err := Parse(raw)
	if err != nil {
		return p, file, nil, fmt.Errorf("%s: %w", file, err)
	}
	return p, file, doc, nil
}

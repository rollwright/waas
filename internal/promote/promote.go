// Package promote decides whether an environment takes the image another
// one runs instead of building its own: when that image was built from the
// code being delivered.
package promote

import (
	"context"
	"fmt"
	"regexp"

	"github.com/rollwright/waas/internal/source"
)

// tagRE finds the commit in a WaaS tag, build-<run>-sha-<commit>.
var tagRE = regexp.MustCompile(`-sha-([0-9a-f]{7,40})$`)

// Decision is whether to promote, and why.
type Decision struct {
	Promote bool   `json:"promote"`
	Reason  string `json:"reason"`
	// Repository and Tag are the source image.
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
}

// Decide says whether the source image, repository:tag, was built from
// commit: its tag names a commit, and compare finds no file changed between
// the two. Anything else builds; a comparison that fails builds too.
func Decide(ctx context.Context, repository, tag, commit string, compare source.Compare) Decision {
	d := Decision{Repository: repository, Tag: tag}
	m := tagRE.FindStringSubmatch(tag)
	if m == nil {
		d.Reason = fmt.Sprintf("no promotable tag (%q): building", tag)
		return d
	}
	files, err := compare.Changed(ctx, m[1], commit)
	switch {
	case err != nil:
		d.Reason = fmt.Sprintf("can't compare %s with %s (%v): building", m[1], commit, err)
	case files > 0:
		d.Reason = fmt.Sprintf("%s differs from %s (%d files): building", tag, commit, files)
	default:
		d.Promote = true
		d.Reason = fmt.Sprintf("%s is the code being delivered: promoting", tag)
	}
	return d
}

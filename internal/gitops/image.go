package gitops

import (
	"fmt"
	"regexp"
	"strings"
)

// Image is what a deployment writes: its repository (registry/name), tag
// and digest.
type Image struct {
	Repository string
	Tag        string
	// Digest is sha256:…; a full reference's digest (name@sha256:…) is
	// cut down to it.
	Digest string
}

var digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Ref is the full image, repository:tag.
func (i Image) Ref() string { return i.Repository + ":" + i.Tag }

func (i Image) digest() string { return i.Digest[strings.LastIndex(i.Digest, "@")+1:] }

// Shown is the image as written, for a summary: the tag, or the full image
// when the repository is written, then @digest when that is.
func (i Image) Shown(p Paths) string {
	s := i.Tag
	if p.Repository != nil || p.Ref != nil {
		s = i.Ref()
	}
	if p.Digest != nil {
		s += "@" + i.digest()
	}
	return s
}

// Holds reports whether doc already holds img at p: every field p writes
// but the digest, which is not known before the image is built. A target
// writing only the digest never holds it.
func Holds(doc *Doc, p Paths, img Image) (bool, error) {
	compared := 0
	for _, f := range []struct {
		at   Path
		want string
	}{{p.Tag, img.Tag}, {p.Repository, img.Repository}, {p.Ref, img.Ref()}} {
		if f.at == nil {
			continue
		}
		compared++
		have, _, err := doc.Get(f.at)
		if err != nil {
			return false, err
		}
		if have != f.want {
			return false, nil
		}
	}
	return compared > 0, nil
}

// Write writes img's fields at p into doc.
func Write(doc *Doc, p Paths, img Image) error {
	if img.Tag == "" && (p.Tag != nil || p.Ref != nil) {
		return fmt.Errorf("the target writes the tag, and no tag was given")
	}
	if img.Repository == "" && (p.Repository != nil || p.Ref != nil) {
		return fmt.Errorf("the target writes the image repository, and none was given")
	}
	if p.Digest != nil && !digestRE.MatchString(img.digest()) {
		return fmt.Errorf("the target writes the digest, and %q is not one (sha256:…)", img.Digest)
	}
	for _, f := range []struct {
		at    Path
		value string
	}{{p.Tag, img.Tag}, {p.Repository, img.Repository}, {p.Ref, img.Ref()}, {p.Digest, img.digest()}} {
		if f.at == nil {
			continue
		}
		if err := doc.Set(f.at, f.value); err != nil {
			return err
		}
	}
	return nil
}

// Read is the image doc holds at p, as promotion reads the source
// environment's: the tag, the repository, and from a full image both
// (registry/name:tag, any @digest dropped). A field not there is "".
func Read(doc *Doc, p Paths) (Image, error) {
	var img Image
	get := func(at Path) (string, error) {
		if at == nil {
			return "", nil
		}
		v, _, err := doc.Get(at)
		return v, err
	}
	var err error
	if img.Tag, err = get(p.Tag); err != nil {
		return img, err
	}
	if img.Repository, err = get(p.Repository); err != nil {
		return img, err
	}
	ref, err := get(p.Ref)
	if err != nil {
		return img, err
	}
	if ref, _, _ = strings.Cut(ref, "@"); ref != "" {
		// A colon before the last / is a registry's port, not a tag.
		if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
			img.Repository, img.Tag = ref[:i], ref[i+1:]
		}
	}
	return img, nil
}

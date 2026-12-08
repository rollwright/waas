package gitops

import (
	"strings"
	"testing"
)

const images = `services:
  tag-only:
    tag: build-1-sha-aaaaaaa
  repo-and-tag:
    image:
      repository: registry.example.dev/shop/api
      tag: build-2-sha-bbbbbbb
  full:
    image: registry.example.dev:5000/shop/web:build-3-sha-ccccccc@sha256:0000000000000000000000000000000000000000000000000000000000000000
`

func paths(t *testing.T, tag, repo, ref, digest string) Paths {
	t.Helper()
	var p Paths
	for _, f := range []struct {
		at  string
		out *Path
	}{{tag, &p.Tag}, {repo, &p.Repository}, {ref, &p.Ref}, {digest, &p.Digest}} {
		if f.at != "" {
			*f.out = path(f.at)
		}
	}
	return p
}

func TestHoldsAndRead(t *testing.T) {
	doc, err := Parse([]byte(images))
	if err != nil {
		t.Fatal(err)
	}
	tagOnly := paths(t, "services.tag-only.tag", "", "", "")
	repoTag := paths(t, "services.repo-and-tag.image.tag", "services.repo-and-tag.image.repository", "", "")
	full := paths(t, "", "", "services.full.image", "")
	digestOnly := paths(t, "", "", "", "services.tag-only.digest")

	for name, tc := range map[string]struct {
		p    Paths
		img  Image
		want bool
	}{
		"tag same":         {tagOnly, Image{Tag: "build-1-sha-aaaaaaa"}, true},
		"tag differs":      {tagOnly, Image{Tag: "build-9-sha-aaaaaaa"}, false},
		"repo and tag":     {repoTag, Image{Repository: "registry.example.dev/shop/api", Tag: "build-2-sha-bbbbbbb"}, true},
		"repo differs":     {repoTag, Image{Repository: "other/api", Tag: "build-2-sha-bbbbbbb"}, false},
		"full ref, digest": {full, Image{Repository: "registry.example.dev:5000/shop/web", Tag: "build-3-sha-ccccccc"}, false},
		"digest only":      {digestOnly, Image{Tag: "x"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Holds(doc, tc.p, tc.img); err != nil || got != tc.want {
				t.Errorf("Holds = %v, %v; want %v", got, err, tc.want)
			}
		})
	}

	if img, err := Read(doc, full); err != nil || img.Repository != "registry.example.dev:5000/shop/web" || img.Tag != "build-3-sha-ccccccc" {
		t.Errorf("full ref read as %+v, %v", img, err)
	}
	if img, _ := Read(doc, repoTag); img.Repository != "registry.example.dev/shop/api" || img.Tag != "build-2-sha-bbbbbbb" {
		t.Errorf("repo and tag read as %+v", img)
	}
}

func TestWrite(t *testing.T) {
	doc, _ := Parse([]byte(images))
	digest := "sha256:" + strings.Repeat("1", 64)
	p := paths(t, "services.repo-and-tag.image.tag", "services.repo-and-tag.image.repository", "", "services.repo-and-tag.image.digest")
	img := Image{Repository: "registry.example.dev/shop/api", Tag: "build-5-sha-ddddddd", Digest: "registry.example.dev/shop/api@" + digest}
	if err := Write(doc, p, img); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Holds(doc, p, img); !ok {
		t.Error("written image not held")
	}
	if v, _, _ := doc.Get(p.Digest); v != digest {
		t.Errorf("digest %q", v)
	}
	if got := img.Shown(p); got != "registry.example.dev/shop/api:build-5-sha-ddddddd@"+digest {
		t.Errorf("shown %q", got)
	}

	for name, tc := range map[string]struct {
		img  Image
		want string
	}{
		"no tag":     {Image{Repository: "r"}, "no tag"},
		"no repo":    {Image{Tag: "t", Digest: digest}, "repository"},
		"bad digest": {Image{Repository: "r", Tag: "t", Digest: "sha256:abc"}, "not one"},
	} {
		if err := Write(doc, p, tc.img); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTargets(t *testing.T) {
	d, err := DefaultTarget("api-staging", "staging")
	if err != nil || d.Path != "environment/staging" || d.Tag != `."services"."api-staging"."tag"` {
		t.Errorf("default: %+v, %v", d, err)
	}
	if _, err := DefaultTarget("api staging", "staging"); err == nil {
		t.Error("a name with a space")
	}
	p, err := Check(d)
	if err != nil || p.Key.Dotted() != "services.api-staging" || p.Tag.Dotted() != "services.api-staging.tag" {
		t.Errorf("check: %+v, %v", p, err)
	}
	for _, bad := range []Target{
		{Path: "../x", Key: d.Key, Tag: d.Tag},
		{Path: "/etc", Key: d.Key, Tag: d.Tag},
		{Path: "env", Key: "services.api", Tag: d.Tag},
		{Path: "env", Key: d.Key},
		{Path: "env", Key: d.Key, Tag: `."a";rm`},
	} {
		if _, err := Check(bad); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}

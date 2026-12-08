package registry

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// local is a registry in memory, as registry:2 would be, and its host.
func local(t *testing.T) (Remote, string) {
	t.Helper()
	srv := httptest.NewServer(ggcr.New())
	t.Cleanup(srv.Close)
	return Remote{Keychain: authn.NewMultiKeychain(), Insecure: true}, strings.TrimPrefix(srv.URL, "http://")
}

func push(t *testing.T, ref string, index bool) {
	t.Helper()
	r, err := name.ParseReference(ref, name.Insecure)
	if err != nil {
		t.Fatal(err)
	}
	if index {
		idx, err := random.Index(64, 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		if err := remote.WriteIndex(r, idx); err != nil {
			t.Fatal(err)
		}
		return
	}
	img, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	img = mutate.MediaType(img, "application/vnd.oci.image.manifest.v1+json")
	if err := remote.Write(r, img); err != nil {
		t.Fatal(err)
	}
}

func TestRemote(t *testing.T) {
	ctx := context.Background()
	reg, host := local(t)
	src := host + "/shop/api:build-1-sha-aaaaaaa"
	push(t, src, false)

	digest, err := reg.Digest(ctx, src)
	if err != nil || !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("digest %q, %v", digest, err)
	}
	if ok, err := reg.Exists(ctx, src); err != nil || !ok {
		t.Errorf("exists: %v, %v", ok, err)
	}
	if ok, err := reg.Exists(ctx, host+"/shop/api:nope"); err != nil || ok {
		t.Errorf("missing: %v, %v", ok, err)
	}

	dst := host + "/shop/api-production:build-1-sha-aaaaaaa"
	if err := reg.Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	if d, err := reg.Digest(ctx, dst); err != nil || d != digest {
		t.Errorf("the copy's digest %q, %v; want %s", d, err, digest)
	}

	// A multi-platform image copies whole.
	multi := host + "/shop/web:build-2-sha-bbbbbbb"
	push(t, multi, true)
	if err := reg.Copy(ctx, multi, host+"/shop/web-production:build-2-sha-bbbbbbb"); err != nil {
		t.Fatal(err)
	}
	a, _ := reg.Digest(ctx, multi)
	b, _ := reg.Digest(ctx, host+"/shop/web-production:build-2-sha-bbbbbbb")
	if a != b {
		t.Errorf("index copy: %s != %s", a, b)
	}

	if err := reg.CheckPush(ctx, host+"/shop/api"); err != nil {
		t.Errorf("check push: %v", err)
	}
	if _, err := reg.Digest(ctx, "not a ref"); err == nil {
		t.Error("a bad reference: no error")
	}
}

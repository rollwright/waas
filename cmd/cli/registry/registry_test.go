package registry

import (
	"bytes"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/rollwright/waas/internal/ci"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	t.Setenv("DOCKER_CONFIG", t.TempDir()) // no credentials: the local registry needs none
	var out bytes.Buffer
	cmd := Command(func() ci.Context { return &ci.Plain{} })
	cmd.SetArgs(append(args, "--insecure"))
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	return strings.TrimSpace(out.String()), err
}

func TestRegistry(t *testing.T) {
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	src := host + "/shop/api:build-1-sha-aaaaaaa"
	img, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := name.ParseReference(src, name.Insecure)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(ref, img); err != nil {
		t.Fatal(err)
	}

	digest, err := run(t, "digest", src)
	if err != nil || !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("digest %q, %v", digest, err)
	}
	if out, err := run(t, "exists", src); err != nil || out != "true" {
		t.Errorf("exists: %q, %v", out, err)
	}
	dst := host + "/shop/api-production:build-1-sha-aaaaaaa"
	if out, err := run(t, "exists", dst); err != nil || out != "false" {
		t.Errorf("not yet copied: %q, %v", out, err)
	}
	if _, err := run(t, "copy", src, dst); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "digest", dst); err != nil || out != digest {
		t.Errorf("the copy: %q, %v; want %s", out, err, digest)
	}
	if _, err := run(t, "check-push", host+"/shop/api"); err != nil {
		t.Errorf("check-push: %v", err)
	}
	if _, err := run(t, "digest", "not a ref"); err == nil {
		t.Error("a bad reference: no error")
	}
}

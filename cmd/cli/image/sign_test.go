package image

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/command"
)

// image pushes an image to a registry in memory and returns name:tag and
// its digest.
func pushed(t *testing.T) (string, string) {
	t.Helper()
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	srv := httptest.NewServer(ggcr.New())
	t.Cleanup(srv.Close)
	img, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	tagged := strings.TrimPrefix(srv.URL, "http://") + "/shop/api:build-1-sha-aaaaaaa"
	r, err := name.ParseReference(tagged, name.Insecure)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(r, img); err != nil {
		t.Fatal(err)
	}
	d, _ := img.Digest()
	return tagged, d.String()
}

// signing runs waas image with args as GitHub Actions, cosign answering with exit, and
// returns the outputs, what cosign ran with, and the error.
func signing(t *testing.T, exit int, args ...string) (string, []string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	t.Setenv("GITHUB_OUTPUT", out)
	var cosign []string
	defer command.Fake(func(c command.Command) command.Result {
		cosign = c.Args
		return command.Result{ExitCode: exit}
	})()
	c := Command(func() ci.Context { return ci.GitHub{} })
	c.SetArgs(append(args, "--insecure"))
	c.SetOut(io.Discard)
	c.SetErr(&bytes.Buffer{})
	err := c.Execute()
	raw, _ := os.ReadFile(out)
	return string(raw), cosign, err
}

func TestSign(t *testing.T) {
	tagged, digest := pushed(t)
	repo := tagged[:strings.LastIndex(tagged, ":")]

	out, cosign, err := signing(t, 0, "sign", tagged, "--key", "gcpkms://k")
	if err != nil {
		t.Fatal(err)
	}
	if got := cosign[len(cosign)-1]; got != repo+"@"+digest {
		t.Errorf("signed %s; want the digest %s@%s", got, repo, digest)
	}
	if !strings.Contains(out, "\ntrue\n") || !strings.Contains(out, repo+"@"+digest) {
		t.Errorf("outputs:\n%s", out)
	}

	// Off: nothing runs.
	out, cosign, err = signing(t, 0, "sign", tagged)
	if err != nil || cosign != nil || !strings.Contains(out, "\nfalse\n") {
		t.Errorf("off: ran %v, %v\n%s", cosign, err, out)
	}
	// A failed signing fails.
	if _, _, err := signing(t, 1, "sign", tagged, "--keyless"); err == nil {
		t.Error("failed signing: no error")
	}
	if _, _, err := signing(t, 0, "sign", tagged, "--key", "k", "--keyless"); err == nil {
		t.Error("--key and --keyless: no error")
	}
}

func TestVerify(t *testing.T) {
	tagged, _ := pushed(t)

	if out, _, err := signing(t, 0, "verify", tagged, "--key", "cosign.pub"); err != nil || !strings.Contains(out, "\ntrue\n") {
		t.Errorf("valid: %v\n%s", err, out)
	}
	if _, _, err := signing(t, 1, "verify", tagged, "--key", "cosign.pub"); err == nil {
		t.Error("invalid: no error")
	}
	if out, _, err := signing(t, 1, "verify", tagged, "--key", "cosign.pub", "--no-fail"); err != nil || !strings.Contains(out, "\nfalse\n") {
		t.Errorf("invalid, --no-fail: %v\n%s", err, out)
	}
	// An image that isn't there is not verified either.
	if out, _, err := signing(t, 0, "verify", tagged+"-missing", "--key", "cosign.pub", "--no-fail"); err != nil || !strings.Contains(out, "\nfalse\n") {
		t.Errorf("missing, --no-fail: %v\n%s", err, out)
	}
	// Keyless needs whom to trust, even with --no-fail: that's configuration.
	if _, cosign, err := signing(t, 0, "verify", tagged, "--keyless", "--no-fail"); err == nil || cosign != nil {
		t.Errorf("keyless without identity: ran %v, %v", cosign, err)
	}
	// Off: verified, nothing runs.
	if out, cosign, err := signing(t, 1, "verify", tagged); err != nil || cosign != nil || !strings.Contains(out, "\ntrue\n") {
		t.Errorf("off: ran %v, %v\n%s", cosign, err, out)
	}
}

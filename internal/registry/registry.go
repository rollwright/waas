// Package registry asks an OCI image registry about images, and copies
// them: any registry, through go-containerregistry. Credentials come from
// the Docker config (docker login, credential helpers) and, for Google's
// registries, from Google's application default credentials, so a CI only
// has to sign in.
package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/google"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// Registry is what WaaS asks of a registry.
type Registry interface {
	// Digest is the digest (sha256:…) of ref, registry/name:tag.
	Digest(ctx context.Context, ref string) (string, error)
	// Exists reports whether ref is in the registry.
	Exists(ctx context.Context, ref string) (bool, error)
	// Copy copies src to dst, both registry/name:tag. Inside one registry
	// the layers are mounted, not pulled and pushed again.
	Copy(ctx context.Context, src, dst string) error
	// CheckPush checks that images can be pushed to repository,
	// registry/name, without pushing one.
	CheckPush(ctx context.Context, repository string) error
}

// Remote is a Registry over the network.
type Remote struct {
	// Keychain finds credentials; nil is the Docker config, then Google's.
	Keychain authn.Keychain
	// Transport carries the requests; nil is the default.
	Transport http.RoundTripper
	// Insecure allows plain HTTP, for a local registry.
	Insecure bool
}

var _ Registry = Remote{}

func (r Remote) options(ctx context.Context) []remote.Option {
	kc := r.Keychain
	if kc == nil {
		kc = authn.NewMultiKeychain(authn.DefaultKeychain, google.Keychain)
	}
	opts := []remote.Option{remote.WithContext(ctx), remote.WithAuthFromKeychain(kc)}
	if r.Transport != nil {
		opts = append(opts, remote.WithTransport(r.Transport))
	}
	return opts
}

func (r Remote) nameOptions() []name.Option {
	if r.Insecure {
		return []name.Option{name.Insecure}
	}
	return nil
}

func (r Remote) ref(s string) (name.Reference, error) {
	ref, err := name.ParseReference(s, r.nameOptions()...)
	if err != nil {
		return nil, fmt.Errorf("%q is not an image reference: %w", s, err)
	}
	return ref, nil
}

func (r Remote) Digest(ctx context.Context, s string) (string, error) {
	ref, err := r.ref(s)
	if err != nil {
		return "", err
	}
	desc, err := remote.Head(ref, r.options(ctx)...)
	if err != nil {
		return "", fmt.Errorf("the digest of %s: %w", s, err)
	}
	return desc.Digest.String(), nil
}

func (r Remote) Exists(ctx context.Context, s string) (bool, error) {
	ref, err := r.ref(s)
	if err != nil {
		return false, err
	}
	if _, err := remote.Head(ref, r.options(ctx)...); err != nil {
		var terr *transport.Error
		if errors.As(err, &terr) && terr.StatusCode == http.StatusNotFound {
			return false, nil
		}
		return false, fmt.Errorf("looking for %s: %w", s, err)
	}
	return true, nil
}

func (r Remote) Copy(ctx context.Context, src, dst string) error {
	from, err := r.ref(src)
	if err != nil {
		return err
	}
	to, err := r.ref(dst)
	if err != nil {
		return err
	}
	desc, err := remote.Get(from, r.options(ctx)...)
	if err != nil {
		return fmt.Errorf("reading %s: %w", src, err)
	}
	if desc.MediaType.IsIndex() {
		idx, err := desc.ImageIndex()
		if err != nil {
			return err
		}
		err = remote.WriteIndex(to, idx, r.options(ctx)...)
		if err != nil {
			return fmt.Errorf("copying %s to %s: %w", src, dst, err)
		}
		return nil
	}
	img, err := desc.Image()
	if err != nil {
		return err
	}
	if err := remote.Write(to, img, r.options(ctx)...); err != nil {
		return fmt.Errorf("copying %s to %s: %w", src, dst, err)
	}
	return nil
}

func (r Remote) CheckPush(ctx context.Context, repository string) error {
	repo, err := name.NewRepository(strings.TrimSuffix(repository, "/"), r.nameOptions()...)
	if err != nil {
		return fmt.Errorf("%q is not an image repository: %w", repository, err)
	}
	kc := r.Keychain
	if kc == nil {
		kc = authn.NewMultiKeychain(authn.DefaultKeychain, google.Keychain)
	}
	tr := r.Transport
	if tr == nil {
		tr = remote.DefaultTransport
	}
	if err := remote.CheckPushPermission(repo.Tag("waas-preflight"), kc, tr); err != nil {
		return fmt.Errorf("can't push to %s: %w", repository, err)
	}
	return nil
}

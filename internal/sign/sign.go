// Package sign signs images and verifies their signatures, by digest: a
// tag can be moved to other content, a digest can't. Cosign does the
// signing, through internal/command: with a key (KMS or a file; nothing goes
// to a public transparency log), or keyless with the CI's OIDC identity
// (recorded in Sigstore's public log). Cosign finds the identity itself:
// GitHub Actions' token from the job (id-token: write), anywhere else the
// token in SIGSTORE_ID_TOKEN, such as a GitLab id_tokens entry with the
// audience sigstore.
package sign

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"

	"github.com/rollwright/waas/internal/command"
)

// Signer signs an image, given by digest: name@sha256:….
type Signer interface {
	Sign(ctx context.Context, ref string) error
}

// Verifier checks an image's signature, given by digest. An image without
// a valid signature is an error.
type Verifier interface {
	Verify(ctx context.Context, ref string) error
}

// Key signs and verifies with a cosign key reference: gcpkms://…,
// awskms://…, hashivault://…, or a file (its password in COSIGN_PASSWORD).
// For verifying, a file may be the public key.
type Key struct{ Ref string }

var (
	_ Signer   = Key{}
	_ Verifier = Key{}
)

// Sign keeps the signature out of the transparency log. Cosign 3 takes the
// log from a signing config by default and refuses --tlog-upload=false with
// one, so the config is turned off: cosign 2.6 or later.
func (k Key) Sign(ctx context.Context, ref string) error {
	return cosign(ctx, "sign", "--yes", "--key", k.Ref, "--use-signing-config=false", "--tlog-upload=false", ref)
}

func (k Key) Verify(ctx context.Context, ref string) error {
	return cosign(ctx, "verify", "--key", k.Ref, "--insecure-ignore-tlog=true", ref)
}

// Keyless signs with the CI's OIDC identity, and verifies that one matching
// Identity, from Issuer, signed.
type Keyless struct {
	// Identity is a regular expression the signer's identity must match:
	// for GitHub Actions the workflow's URL, for GitLab the project's.
	Identity string
	// Issuer is the OIDC issuer: https://token.actions.githubusercontent.com,
	// https://gitlab.com, ….
	Issuer string
	// Repository, when set, is the owner/name the signing GitHub Actions
	// workflow ran in: a claim GitHub's certificates alone carry.
	Repository string
}

var (
	_ Signer   = Keyless{}
	_ Verifier = Keyless{}
)

func (Keyless) Sign(ctx context.Context, ref string) error {
	return cosign(ctx, "sign", "--yes", ref)
}

func (k Keyless) Verify(ctx context.Context, ref string) error {
	if k.Identity == "" || k.Issuer == "" {
		return fmt.Errorf("verifying keyless needs the signer's identity and issuer")
	}
	args := []string{"verify", "--certificate-identity-regexp", k.Identity, "--certificate-oidc-issuer", k.Issuer}
	if k.Repository != "" {
		args = append(args, "--certificate-github-workflow-repository", k.Repository)
	}
	return cosign(ctx, append(args, ref)...)
}

// None signs nothing, and takes every image as verified: signing is off.
type None struct{}

var (
	_ Signer   = None{}
	_ Verifier = None{}
)

func (None) Sign(context.Context, string) error   { return nil }
func (None) Verify(context.Context, string) error { return nil }

// cosign runs cosign; failing, the error names the command and ends with
// its output.
func cosign(ctx context.Context, args ...string) error {
	return command.Exec(ctx, command.Args("cosign", args...))
}

// ByDigest is image, name:tag or name@digest, as name@digest: digest, the
// one the registry gives, replaces any tag or digest it had.
func ByDigest(image, digest string, opts ...name.Option) (string, error) {
	if !strings.HasPrefix(digest, "sha256:") {
		return "", fmt.Errorf("%q is not a digest", digest)
	}
	ref, err := name.ParseReference(image, opts...)
	if err != nil {
		return "", fmt.Errorf("%q is not an image reference: %w", image, err)
	}
	return ref.Context().Name() + "@" + digest, nil
}

// From is the signer and verifier a configuration asks for: a key, keyless
// (verifying identity from issuer, and with repository GitHub's workflow
// repository claim), or neither, None.
func From(key string, keyless bool, identity, issuer, repository string) (Signer, Verifier, error) {
	switch {
	case key != "" && keyless:
		return nil, nil, fmt.Errorf("sign with a key or keyless, not both")
	case key != "":
		return Key{Ref: key}, Key{Ref: key}, nil
	case keyless:
		return Keyless{}, Keyless{Identity: identity, Issuer: issuer, Repository: repository}, nil
	}
	return None{}, None{}, nil
}

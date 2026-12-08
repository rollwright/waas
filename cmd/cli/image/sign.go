package image

import (
	"errors"
	"fmt"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/registry"
	"github.com/rollwright/waas/internal/sign"
)

// how is the signing a command was asked for: a key, keyless, or none.
type how struct {
	key                          string
	keyless                      bool
	identity, issuer, repository string
	insecure                     *bool // waas image --insecure
}

func (h *how) flags(f *pflag.FlagSet, verify bool) {
	f.StringVar(&h.key, "key", "", "a cosign key reference: gcpkms://…, awskms://…, hashivault://… or a file")
	f.BoolVar(&h.keyless, "keyless", false, "keyless, with the CI's OIDC identity")
	if verify {
		f.StringVar(&h.identity, "identity", "", "keyless: a regular expression the signer's identity must match")
		f.StringVar(&h.issuer, "issuer", "", "keyless: the OIDC issuer, such as https://token.actions.githubusercontent.com")
		f.StringVar(&h.repository, "github-repository", "", "keyless, signed in GitHub Actions: the owner/name the signing workflow ran in")
	}
}

// pick is the signer and verifier asked for; neither flag is sign.None.
func (h *how) pick(verify bool) (interface {
	sign.Signer
	sign.Verifier
}, error) {
	switch {
	case h.key != "" && h.keyless:
		return nil, errors.New("give --key or --keyless, not both")
	case h.key != "":
		return sign.Key{Ref: h.key}, nil
	case h.keyless:
		if verify && (h.identity == "" || h.issuer == "") {
			return nil, errors.New("--keyless verifying needs --identity and --issuer")
		}
		return sign.Keyless{Identity: h.identity, Issuer: h.issuer, Repository: h.repository}, nil
	}
	return sign.None{}, nil
}

// byDigest is image as name@digest, the digest asked of the registry.
func (h *how) byDigest(cmd *cobra.Command, image string) (string, error) {
	digest, err := (registry.Remote{Insecure: *h.insecure}).Digest(cmd.Context(), image)
	if err != nil {
		return "", err
	}
	var opts []name.Option
	if *h.insecure {
		opts = append(opts, name.Insecure)
	}
	return sign.ByDigest(image, digest, opts...)
}

// signCmd is waas image sign.
func signCmd(getCI func() ci.Context, insecure *bool) *cobra.Command {
	h := how{insecure: insecure}
	cmd := &cobra.Command{
		Use:   "sign IMAGE",
		Short: "sign an image by digest",
		Long: `Signs IMAGE (name:tag or name@digest) by its digest, with cosign: with --key
(nothing goes to a public transparency log), or --keyless with the CI's OIDC
identity (recorded in Sigstore's public log). Cosign finds the identity: in
GitHub Actions the job's token (id-token: write), elsewhere SIGSTORE_ID_TOKEN.
Neither flag: nothing is signed. Outputs signed, and digest_ref, the signed
name@digest.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := h.pick(false)
			if err != nil {
				return err
			}
			if _, off := s.(sign.None); off {
				fmt.Fprintln(cmd.OutOrStdout(), "ℹ️ Signing is off: nothing signed")
				return getCI().Output([2]string{"signed", "false"}, [2]string{"digest_ref", ""})
			}
			ref, err := h.byDigest(cmd, args[0])
			if err != nil {
				return err
			}
			if err := s.Sign(cmd.Context(), ref); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "✅ Signed", ref)
			return getCI().Output([2]string{"signed", "true"}, [2]string{"digest_ref", ref})
		},
	}
	h.flags(cmd.Flags(), false)
	return cmd
}

// verifyCmd is waas image verify.
func verifyCmd(getCI func() ci.Context, insecure *bool) *cobra.Command {
	h := how{insecure: insecure}
	var noFail bool
	cmd := &cobra.Command{
		Use:   "verify IMAGE",
		Short: "verify an image's signature, by digest",
		Long: `Verifies the cosign signature of IMAGE's digest: made with --key, or keyless
by an identity matching --identity from --issuer (and, signed in GitHub Actions,
in --github-repository). An image without a valid signature fails; with
--no-fail it outputs verified=false instead, for the caller to decide. Neither
--key nor --keyless: nothing to verify, verified=true.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			v, err := h.pick(true)
			if err != nil {
				return err
			}
			if _, off := v.(sign.None); off {
				fmt.Fprintln(cmd.OutOrStdout(), "ℹ️ Signing is off: nothing to verify")
				return getCI().Output([2]string{"verified", "true"})
			}
			ref, err := h.byDigest(cmd, args[0])
			if err == nil {
				err = v.Verify(cmd.Context(), ref)
			}
			if err != nil {
				if !noFail {
					return fmt.Errorf("%s has no valid signature: %w", args[0], err)
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "⚠️ %s has no valid signature: %v\n", args[0], err)
				return getCI().Output([2]string{"verified", "false"})
			}
			fmt.Fprintln(cmd.OutOrStdout(), "✅ Verified", ref)
			return getCI().Output([2]string{"verified", "true"})
		},
	}
	h.flags(cmd.Flags(), true)
	cmd.Flags().BoolVar(&noFail, "no-fail", false, "no valid signature: output verified=false and succeed")
	return cmd
}

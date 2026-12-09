package services

import (
	"fmt"
	"regexp"
)

// Signing is how images are signed, metadata.signing: with a key, or keyless.
// Without it nothing is signed.
//
//	"signing": { "key": "gcpkms://projects/p/locations/global/keyRings/r/cryptoKeys/images" }
//	"signing": { "keyless": { "enabled": true } }
//
// Images are signed with cosign when built or promoted, and a promotion
// verifies its source image first: signed with the key, or keyless by a
// GitHub Actions workflow that ran in the same repository.
type Signing struct {
	// Key is a cosign key reference (gcpkms://, awskms://, azurekms://,
	// hashivault://, or a file). Signatures stay in the registry: nothing is
	// written to a public transparency log.
	Key string `json:"key,omitempty"`
	// Keyless signs with the workflow's GitHub identity. Each signature is
	// recorded in Sigstore's public transparency log, with the image digest
	// and the identity's organization, repository and workflow.
	Keyless *Keyless `json:"keyless,omitempty"`
}

// Keyless is keyless signing, and what a keyless signature must come from to
// be trusted. Enabled alone is the common case: a GitHub Actions workflow
// that ran in the same repository.
type Keyless struct {
	Enabled bool `json:"enabled"`
	// Identity narrows the signing workflows: a regular expression their
	// identity (https://github.com/<owner>/<repo>/.github/workflows/<file>@<ref>)
	// must match. Default: any.
	Identity string `json:"identity,omitempty"`
	// Issuer is the OIDC issuer; GitHub Actions' by default.
	Issuer string `json:"issuer,omitempty"`
}

// AnyGitHubWorkflow is the identity of every GitHub Actions workflow.
const AnyGitHubWorkflow = "^https://github.com/"

// GitHubIssuer is the OIDC issuer of GitHub Actions.
const GitHubIssuer = "https://token.actions.githubusercontent.com"

// parseSigning reads metadata.signing: exactly one of key and an enabled
// keyless, and a keyless identity that is a valid regular expression.
// Keyless with enabled false signs nothing.
func parseSigning(md object) *Signing {
	sg, ok := md.Object("signing", `an object: {"key": ...} or {"keyless": {"enabled": true}}`)
	if !ok {
		return nil
	}
	sg.Known("a setting: key or keyless", "key", "keyless")
	s := &Signing{}
	if _, set := sg.m["key"]; set {
		if s.Key = sg.Text("key"); s.Key == "" {
			sg.add("%s must be a cosign key reference, such as gcpkms://...", sg.path("key"))
		}
	}
	if _, set := sg.m["keyless"]; set {
		kl, ok := sg.Object("keyless", `an object: {"enabled": true}`)
		if !ok {
			return nil
		}
		kl.Known("a setting: enabled, identity or issuer", "enabled", "identity", "issuer")
		k := &Keyless{Enabled: kl.Bool("enabled"), Identity: kl.Text("identity"), Issuer: GitHubIssuer}
		if kl.Has("identity") {
			if _, err := regexp.Compile(k.Identity); k.Identity == "" || err != nil {
				kl.add("%s must be a regular expression of the workflows trusted to sign", kl.path("identity"))
			}
		}
		if kl.Has("issuer") {
			if k.Issuer = kl.Text("issuer"); k.Issuer == "" {
				kl.add("%s must be an OIDC issuer URL", kl.path("issuer"))
			}
		}
		if k.Enabled {
			if k.Identity == "" {
				k.Identity = AnyGitHubWorkflow
			}
			s.Keyless = k
		}
	}
	if s.Key != "" && s.Keyless != nil {
		sg.add("%s: key and keyless are exclusive", sg.At)
	}
	if s.Key == "" && s.Keyless == nil {
		return nil // nothing to sign with: keyless not enabled
	}
	return s
}

// String says how images are signed.
func (s *Signing) String() string {
	switch {
	case s == nil:
		return "not signed"
	case s.Key != "":
		return fmt.Sprintf("signed with %s", s.Key)
	case s.Keyless.Identity == AnyGitHubWorkflow:
		return "signed keyless, trusted from this repository's workflows"
	default:
		return fmt.Sprintf("signed keyless, trusted from this repository's workflows matching %s", s.Keyless.Identity)
	}
}

package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"sigs.k8s.io/yaml"
)

// Issuer is a CI whose OIDC tokens are trusted, and which of them.
type Issuer struct {
	// Name prefixes who wrote a deployment: github, gitlab.
	Name string `json:"name"`
	// URL is the issuer: https://token.actions.githubusercontent.com for
	// GitHub Actions, the instance's URL for GitLab.
	URL string `json:"url"`
	// Audience is the aud a token must carry: the one the pipeline asked
	// for.
	Audience string `json:"audience"`
	// Claims a token must carry, each one of the values listed: for
	// example repository_owner: [acme] on GitHub, namespace_path: [acme]
	// on GitLab. At least one is required: without it, any repository on
	// the issuer could write.
	Claims map[string][]string `json:"claims"`
	// Identity is the claim naming who wrote a deployment; default
	// repository (GitHub), then project_path (GitLab), then sub.
	Identity string `json:"identity,omitempty"`
}

// OIDCConfig is the OIDC part of the UI's configuration.
type OIDCConfig struct {
	Issuers []Issuer `json:"issuers"`
}

// LoadOIDC reads an OIDCConfig from a YAML or JSON file.
func LoadOIDC(path string) (*OIDC, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the OIDC configuration: %w", err)
	}
	var c OIDCConfig
	if err := yaml.UnmarshalStrict(b, &c); err != nil {
		return nil, fmt.Errorf("reading the OIDC configuration %s: %w", path, err)
	}
	return NewOIDC(c)
}

// NewOIDC checks c and returns the Authenticator it describes. Issuers are
// asked for their keys on first use, so the UI starts without reaching them.
func NewOIDC(c OIDCConfig) (*OIDC, error) {
	if len(c.Issuers) == 0 {
		return nil, errors.New("OIDC: no issuers")
	}
	o := &OIDC{issuers: map[string]*issuer{}}
	var errs []error
	for i, is := range c.Issuers {
		where := fmt.Sprintf("OIDC issuer %d (%s)", i+1, is.URL)
		switch {
		case is.Name == "":
			errs = append(errs, fmt.Errorf("%s: name is required", where))
		case is.URL == "":
			errs = append(errs, fmt.Errorf("%s: url is required", where))
		case is.Audience == "":
			errs = append(errs, fmt.Errorf("%s: audience is required", where))
		case len(is.Claims) == 0:
			errs = append(errs, fmt.Errorf("%s: claims is required, or any repository on it could write", where))
		case o.issuers[is.URL] != nil:
			errs = append(errs, fmt.Errorf("%s: listed twice", where))
		default:
			for claim, values := range is.Claims {
				if len(values) == 0 {
					errs = append(errs, fmt.Errorf("%s: claim %s lists no values", where, claim))
				}
			}
			o.issuers[is.URL] = &issuer{Issuer: is}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return o, nil
}

// OIDC trusts the tokens of the issuers it was made with.
type OIDC struct {
	issuers map[string]*issuer // by URL
}

// issuer is an Issuer and, once reached, its verifier.
type issuer struct {
	Issuer
	mu       sync.Mutex
	verifier *oidc.IDTokenVerifier
}

func (o *OIDC) Authenticate(r *http.Request) (Identity, error) {
	raw := bearer(r)
	iss, err := unverifiedIssuer(raw)
	if err != nil {
		return Identity{}, err
	}
	is := o.issuers[iss]
	if is == nil {
		return Identity{}, fmt.Errorf("tokens from %s are not trusted", iss)
	}
	v, err := is.verifierFor(r.Context())
	if err != nil {
		return Identity{}, err
	}
	tok, err := v.Verify(r.Context(), raw)
	if err != nil {
		return Identity{}, fmt.Errorf("the token: %w", err)
	}
	var claims map[string]any
	if err := tok.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("the token's claims: %w", err)
	}
	for claim, allowed := range is.Claims {
		got, _ := claims[claim].(string)
		if !slices.Contains(allowed, got) {
			return Identity{}, fmt.Errorf("the token's %s is %q, not one of %s", claim, got, strings.Join(allowed, ", "))
		}
	}
	return Identity{Name: is.Name + ":" + is.who(claims)}, nil
}

// who is the token's identity claim.
func (is *issuer) who(claims map[string]any) string {
	names := []string{"repository", "project_path", "sub"}
	if is.Identity != "" {
		names = []string{is.Identity}
	}
	for _, n := range names {
		if v, _ := claims[n].(string); v != "" {
			return v
		}
	}
	return "unknown"
}

// verifierFor is the issuer's verifier, made on first use; a failure is
// tried again on the next request.
func (is *issuer) verifierFor(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	is.mu.Lock()
	defer is.mu.Unlock()
	if is.verifier != nil {
		return is.verifier, nil
	}
	// The provider outlives this request: it fetches keys later too.
	p, err := oidc.NewProvider(context.WithoutCancel(ctx), is.URL)
	if err != nil {
		return nil, fmt.Errorf("reaching the issuer %s: %w", is.URL, err)
	}
	is.verifier = p.Verifier(&oidc.Config{ClientID: is.Audience})
	return is.verifier, nil
}

// unverifiedIssuer is the iss of a JWT, read without checking it: only to
// choose the issuer that then verifies it.
func unverifiedIssuer(raw string) (string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", errors.New("the token is not a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errors.New("the token is not a JWT")
	}
	var c struct {
		Iss string `json:"iss"`
	}
	if err := json.Unmarshal(payload, &c); err != nil || c.Iss == "" {
		return "", errors.New("the token has no issuer")
	}
	return c.Iss, nil
}

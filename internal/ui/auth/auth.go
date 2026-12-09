// Package auth decides who is writing to the WaaS UI: a pipeline sending
// an API key or its CI's OIDC token, either as Authorization: Bearer.
// Reading is guarded by package login, when people sign in, or in front of
// the UI.
package auth

import (
	"errors"
	"net/http"
	"strings"
)

// Identity is who wrote a deployment.
type Identity struct {
	// Name is key:<name> for an API key, <issuer>:<who> for a token.
	Name string
}

// ErrNoCredentials is a request with neither a key nor a token.
var ErrNoCredentials = errors.New("no credentials: send an API key or an OIDC token as Authorization: Bearer")

// Authenticator says who sent a request, or why it can't be trusted.
type Authenticator interface {
	Authenticate(r *http.Request) (Identity, error)
}

var (
	_ Authenticator = Either{}
	_ Authenticator = (*Keys)(nil)
	_ Authenticator = (*OIDC)(nil)
)

// Either accepts a request a key or a token vouches for. The bearer is
// tried as a key first; one that isn't a key and is a JWT goes to Tokens.
// A nil one accepts nothing.
type Either struct {
	Keys   *Keys
	Tokens *OIDC
}

func (e Either) Authenticate(r *http.Request) (Identity, error) {
	raw := bearer(r)
	if raw == "" {
		return Identity{}, ErrNoCredentials
	}
	if e.Keys != nil {
		if id, err := e.Keys.Authenticate(r); err == nil {
			return id, nil
		}
	}
	if isJWT(raw) {
		if e.Tokens == nil {
			return Identity{}, errors.New("OIDC tokens are not accepted here")
		}
		return e.Tokens.Authenticate(r)
	}
	if e.Keys == nil {
		return Identity{}, errors.New("API keys are not accepted here")
	}
	return Identity{}, errUnknownKey
}

// isJWT reports whether raw has a JWT's shape: three base64url parts.
func isJWT(raw string) bool {
	_, err := unverifiedIssuer(raw)
	return err == nil
}

// bearer is the request's bearer token, or "".
func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

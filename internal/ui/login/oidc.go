package login

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// openID signs people in with an OpenID Connect provider and admits those
// whose ID token carries the claims asked for.
type openID struct {
	p    ProviderConfig
	base oauth2.Config

	mu       sync.Mutex
	oc       *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

var _ provider = (*openID)(nil)

func newOIDC(p ProviderConfig, oc oauth2.Config) *openID {
	return &openID{p: p, base: oc}
}

func (o *openID) scopes() []string {
	s := o.p.Scopes
	if len(s) == 0 {
		s = []string{"profile", "email"}
	}
	return append([]string{oidc.ScopeOpenID}, s...)
}

// config reaches the provider on first use; a failure is tried again on
// the next sign-in.
func (o *openID) config(ctx context.Context) (*oauth2.Config, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.oc != nil {
		return o.oc, nil
	}
	// The provider outlives this request: it fetches keys later too.
	p, err := oidc.NewProvider(context.WithoutCancel(ctx), o.p.Issuer)
	if err != nil {
		return nil, fmt.Errorf("reaching %s: %w", o.p.Issuer, err)
	}
	oc := o.base
	oc.Endpoint = p.Endpoint()
	oc.Scopes = o.scopes()
	o.oc = &oc
	o.verifier = p.Verifier(&oidc.Config{ClientID: o.p.ClientID})
	return o.oc, nil
}

func (o *openID) identify(ctx context.Context, tok *oauth2.Token, nonce string) (string, error) {
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return "", errors.New("no ID token came back")
	}
	o.mu.Lock()
	v := o.verifier
	o.mu.Unlock()
	if v == nil {
		return "", errors.New("the provider wasn't reached")
	}
	id, err := v.Verify(ctx, raw)
	if err != nil {
		return "", fmt.Errorf("the ID token: %w", err)
	}
	if id.Nonce != nonce {
		return "", errors.New("the ID token's nonce isn't the one sent")
	}
	var claims map[string]any
	if err := id.Claims(&claims); err != nil {
		return "", fmt.Errorf("the ID token's claims: %w", err)
	}
	who := name(claims)
	for claim, allowed := range o.p.Claims {
		if !carries(claims[claim], allowed) {
			return "", fmt.Errorf("%s: %s isn't one of %s", who, claim, strings.Join(allowed, ", "))
		}
	}
	return who, nil
}

// carries reports whether a claim, a string or a list of them (groups), is
// or holds one of allowed.
func carries(claim any, allowed []string) bool {
	switch v := claim.(type) {
	case string:
		return slices.Contains(allowed, v)
	case []any:
		for _, e := range v {
			if s, ok := e.(string); ok && slices.Contains(allowed, s) {
				return true
			}
		}
	}
	return false
}

// name is who the claims are about, for people to read.
func name(claims map[string]any) string {
	for _, n := range []string{"preferred_username", "email", "nickname", "name", "sub"} {
		if v, _ := claims[n].(string); v != "" {
			return v
		}
	}
	return "unknown"
}

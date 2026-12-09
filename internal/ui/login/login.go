// Package login signs people in to the WaaS UI to read it: with GitHub
// (members of an organization or a team), or with any OIDC provider (GitLab,
// Google, Keycloak, Entra, Okta) whose ID token carries the claims asked for.
// A signed-in reader holds a session, a signed cookie; pipelines don't sign
// in, they record with a key or a token (see package auth).
package login

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"sigs.k8s.io/yaml"
)

// Config is how people sign in, read from a YAML or JSON file.
type Config struct {
	// URL is the UI's address, https://waas.example.com: where providers
	// send people back to (<url>/auth/callback/<provider>).
	URL string `json:"url"`
	// SessionHours is how long a sign-in lasts; default 12.
	SessionHours int `json:"sessionHours,omitempty"`
	// Providers are who people sign in with, in the order shown.
	Providers []ProviderConfig `json:"providers"`
}

// ProviderConfig is one way to sign in.
type ProviderConfig struct {
	// Name is the provider in paths and on the sign-in page: github,
	// gitlab.
	Name string `json:"name"`
	// Title is the provider on the sign-in page: GitHub, GitLab; default
	// its name.
	Title string `json:"title,omitempty"`
	// Type is github, or oidc for any OpenID Connect provider.
	Type string `json:"type"`
	// ClientID is the OAuth application's id.
	ClientID string `json:"clientID"`
	// ClientSecretEnv names the environment variable holding the OAuth
	// application's secret.
	ClientSecretEnv string `json:"clientSecretEnv"`

	// URL is a GitHub Enterprise Server's address; default github.com.
	URL string `json:"url,omitempty"`
	// Orgs and Teams (org/team-slug) admit their members, on GitHub; at
	// least one of them.
	Orgs  []string `json:"orgs,omitempty"`
	Teams []string `json:"teams,omitempty"`

	// Issuer is the OIDC provider: https://gitlab.com, https://accounts.google.com.
	Issuer string `json:"issuer,omitempty"`
	// Scopes are asked for besides openid; default profile and email.
	Scopes []string `json:"scopes,omitempty"`
	// Claims the ID token must carry, each with one of the values listed:
	// groups: [platform], hd: [example.com]. At least one: without it,
	// anyone with an account at the provider could read.
	Claims map[string][]string `json:"claims,omitempty"`
}

// DefaultSessionHours is how long a sign-in lasts when not set.
const DefaultSessionHours = 12

// Load reads a Config from a YAML or JSON file and makes the Login it
// describes, its sessions signed with key.
func Load(path string, key []byte) (*Login, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the login configuration: %w", err)
	}
	var c Config
	if err := yaml.UnmarshalStrict(b, &c); err != nil {
		return nil, fmt.Errorf("reading the login configuration %s: %w", path, err)
	}
	return New(c, key, os.Getenv)
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// New checks c and makes the Login it describes: its client secrets read
// with getenv, its sessions signed with key (at least 32 bytes). OIDC
// providers are reached on first use, so the UI starts without them.
func New(c Config, key []byte, getenv func(string) string) (*Login, error) {
	var errs []error
	if !strings.HasPrefix(c.URL, "https://") && !strings.HasPrefix(c.URL, "http://") {
		errs = append(errs, fmt.Errorf("login: url is required, the UI's address, such as https://waas.example.com"))
	}
	if len(key) < 32 {
		errs = append(errs, errors.New("login: the session key is shorter than 32 bytes"))
	}
	if len(c.Providers) == 0 {
		errs = append(errs, errors.New("login: no providers"))
	}
	hours := c.SessionHours
	if hours == 0 {
		hours = DefaultSessionHours
	}
	if hours < 0 {
		errs = append(errs, errors.New("login: sessionHours is negative"))
	}
	base := strings.TrimSuffix(c.URL, "/")
	l := &Login{
		base:     base,
		secure:   strings.HasPrefix(base, "https://"),
		sessions: sessions{key: key},
		lifetime: time.Duration(hours) * time.Hour,
		byName:   map[string]provider{},
	}
	for i, p := range c.Providers {
		where := fmt.Sprintf("login provider %d (%s)", i+1, p.Name)
		secret := ""
		if p.ClientSecretEnv != "" {
			secret = getenv(p.ClientSecretEnv)
		}
		var problems []string
		if !namePattern.MatchString(p.Name) {
			problems = append(problems, "name is required: lowercase letters, digits and dashes")
		} else if l.byName[p.Name] != nil {
			problems = append(problems, "listed twice")
		}
		if p.ClientID == "" {
			problems = append(problems, "clientID is required")
		}
		if secret == "" {
			problems = append(problems, fmt.Sprintf("clientSecretEnv must name a set environment variable (%q isn't)", p.ClientSecretEnv))
		}
		oc := oauth2.Config{ClientID: p.ClientID, ClientSecret: secret, RedirectURL: base + "/auth/callback/" + p.Name}
		var prov provider
		switch p.Type {
		case "github":
			if len(p.Orgs) == 0 && len(p.Teams) == 0 {
				problems = append(problems, "orgs or teams is required, or anyone on GitHub could read")
			}
			for _, t := range p.Teams {
				if org, team, ok := strings.Cut(t, "/"); !ok || org == "" || team == "" {
					problems = append(problems, fmt.Sprintf("team %q: org/team-slug", t))
				}
			}
			prov = newGitHub(p, oc)
		case "oidc":
			if p.Issuer == "" {
				problems = append(problems, "issuer is required")
			}
			if len(p.Claims) == 0 {
				problems = append(problems, "claims is required, or anyone with an account there could read")
			}
			for claim, values := range p.Claims {
				if len(values) == 0 {
					problems = append(problems, fmt.Sprintf("claim %s lists no values", claim))
				}
			}
			prov = newOIDC(p, oc)
		default:
			problems = append(problems, fmt.Sprintf("type %q: github or oidc", p.Type))
		}
		if len(problems) > 0 {
			errs = append(errs, fmt.Errorf("%s: %s", where, strings.Join(problems, "; ")))
			continue
		}
		l.byName[p.Name] = prov
		title := p.Title
		if title == "" {
			title = p.Name
		}
		l.shown = append(l.shown, Provider{Name: p.Name, Title: title})
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return l, nil
}

// Login signs people in and checks their sessions.
type Login struct {
	base     string
	secure   bool
	sessions sessions
	lifetime time.Duration
	shown    []Provider
	byName   map[string]provider
	// now is the time; nil is time.Now.
	now func() time.Time
}

// Provider is a way to sign in, as shown.
type Provider struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// Providers are the ways to sign in, in the order shown.
func (l *Login) Providers() []Provider { return l.shown }

func (l *Login) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

// provider is a way to sign in: where to send people, and who they are
// once they're back.
type provider interface {
	// config is the OAuth configuration, with the provider's endpoints.
	config(ctx context.Context) (*oauth2.Config, error)
	// identify is who signed in with tok, if they may read; nonce is the
	// one sent, for an ID token to match.
	identify(ctx context.Context, tok *oauth2.Token, nonce string) (string, error)
}

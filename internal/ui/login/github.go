package login

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/oauth2"
)

// gitHub signs people in with GitHub and admits members of the orgs or
// teams listed.
type gitHub struct {
	p   ProviderConfig
	oc  oauth2.Config
	api string
}

var _ provider = (*gitHub)(nil)

func newGitHub(p ProviderConfig, oc oauth2.Config) *gitHub {
	web, api := "https://github.com", "https://api.github.com"
	if p.URL != "" {
		web = strings.TrimSuffix(p.URL, "/")
		api = web + "/api/v3"
	}
	oc.Endpoint = oauth2.Endpoint{AuthURL: web + "/login/oauth/authorize", TokenURL: web + "/login/oauth/access_token"}
	// read:org lists the orgs and teams someone is in, private memberships
	// too.
	oc.Scopes = []string{"read:user", "read:org"}
	return &gitHub{p: p, oc: oc, api: api}
}

func (g *gitHub) config(context.Context) (*oauth2.Config, error) { return &g.oc, nil }

func (g *gitHub) identify(ctx context.Context, tok *oauth2.Token, _ string) (string, error) {
	client := g.oc.Client(ctx, tok)
	var user struct {
		Login string `json:"login"`
	}
	if err := g.get(client, "/user", &user); err != nil {
		return "", err
	}
	if len(g.p.Orgs) > 0 {
		var orgs []struct {
			Login string `json:"login"`
		}
		if err := g.get(client, "/user/orgs?per_page=100", &orgs); err != nil {
			return "", err
		}
		for _, o := range orgs {
			if slices.ContainsFunc(g.p.Orgs, func(want string) bool { return strings.EqualFold(want, o.Login) }) {
				return user.Login, nil
			}
		}
	}
	if len(g.p.Teams) > 0 {
		var teams []struct {
			Slug         string `json:"slug"`
			Organization struct {
				Login string `json:"login"`
			} `json:"organization"`
		}
		if err := g.get(client, "/user/teams?per_page=100", &teams); err != nil {
			return "", err
		}
		for _, t := range teams {
			if slices.ContainsFunc(g.p.Teams, func(want string) bool { return strings.EqualFold(want, t.Organization.Login+"/"+t.Slug) }) {
				return user.Login, nil
			}
		}
	}
	return "", fmt.Errorf("%s isn't in %s", user.Login, strings.Join(append(slices.Clone(g.p.Orgs), g.p.Teams...), ", "))
}

func (g *gitHub) get(client *http.Client, path string, v any) error {
	req, err := http.NewRequest(http.MethodGet, g.api+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("asking GitHub for %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("asking GitHub for %s: %s", path, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("reading GitHub's %s: %w", path, err)
	}
	return nil
}

package secrets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/oauth2/google"
)

// GCP reads each name as a secret of Google's Secret Manager in Project:
// its latest version, or Version. Credentials are Google's application
// default credentials.
type GCP struct {
	Project string
	// Version is the version read; "" is latest.
	Version string
	// Client makes the requests; nil signs in with the default
	// credentials.
	Client *http.Client
	// API is the Secret Manager address; "" is Google's.
	API string
}

var _ Source = GCP{}

func (g GCP) Get(ctx context.Context, names []string) (map[string]string, error) {
	if g.Project == "" {
		return nil, errors.New("gcp: the project is needed")
	}
	client := g.Client
	if client == nil {
		var err error
		if client, err = google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform"); err != nil {
			return nil, fmt.Errorf("gcp: credentials: %w", err)
		}
	}
	api, version := g.API, g.Version
	if api == "" {
		api = "https://secretmanager.googleapis.com"
	}
	if version == "" {
		version = "latest"
	}
	out := map[string]string{}
	for _, n := range names {
		url := fmt.Sprintf("%s/v1/projects/%s/secrets/%s/versions/%s:access", strings.TrimRight(api, "/"), g.Project, n, version)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("gcp: reading %s: %w", n, err)
		}
		var body struct {
			Payload struct {
				Data string `json:"data"`
			} `json:"payload"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound:
			continue // not held: Load lists it
		case resp.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("gcp: reading %s: %s", n, resp.Status)
		case err != nil:
			return nil, fmt.Errorf("gcp: reading %s: %w", n, err)
		}
		v, err := base64.StdEncoding.DecodeString(body.Payload.Data)
		if err != nil {
			return nil, fmt.Errorf("gcp: %s is not base64: %w", n, err)
		}
		out[n] = string(v)
	}
	return out, nil
}

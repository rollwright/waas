// Package metrics records each deployment with the WaaS API: a Deployment
// is POSTed as JSON to <url>/api/deployments with the key in X-API-Key.
package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Deployment is one deploy of one service, as the WaaS API takes it.
type Deployment struct {
	Environment string `json:"environment"`
	Service     string `json:"service"`
	ServiceType string `json:"service_type"`
	// Status is success or failure.
	Status   string `json:"status"`
	Duration int    `json:"duration_seconds"`
	// Timestamp is when it was recorded, UTC to the microsecond, no zone.
	Timestamp string `json:"timestamp"`
	// Commit is the commit's first seven characters.
	Commit  string `json:"commit_hash"`
	Author  string `json:"commit_author"`
	Message string `json:"commit_message"`
	// RunURL is the CI run's page.
	RunURL   string `json:"actions_url"`
	ImageTag string `json:"image_tag"`
	// RunID is the CI's id of the run.
	RunID       string `json:"pipeline_id"`
	TriggeredBy string `json:"triggered_by"`
}

// Stamp is t as a Deployment's Timestamp.
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000") }

// Short is commit's first seven characters.
func Short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// Recorder records a deployment.
type Recorder interface {
	Record(ctx context.Context, d Deployment) error
}

var (
	_ Recorder = API{}
	_ Recorder = None{}
)

// API is the WaaS API at URL, signed in with Key.
type API struct {
	URL, Key string
	// Client sends the request; nil is a client with a 30-second timeout.
	Client *http.Client
}

// Record POSTs d; any status but 2xx is an error holding the response.
func (a API) Record(ctx context.Context, d Deployment) error {
	body, err := json.Marshal(d)
	if err != nil {
		return err
	}
	url := strings.TrimSuffix(a.URL, "/") + "/api/deployments"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", a.Key)
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("recording the deployment: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		got, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("recording the deployment: %s: %s", resp.Status, strings.TrimSpace(string(got)))
	}
	return nil
}

// None records nothing: no WaaS API is set.
type None struct{}

func (None) Record(context.Context, Deployment) error { return nil }

// New is the API at url with key; url "" is None.
func New(url, key string) Recorder {
	if url == "" {
		return None{}
	}
	return API{URL: url, Key: key}
}

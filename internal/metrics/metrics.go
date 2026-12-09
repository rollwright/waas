// Package metrics records each deployment: a Deployment is POSTed as JSON to
// an endpoint, the WaaS UI's or one of your own, signed in with an API key or
// the CI's OIDC token as Authorization: Bearer.
package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/notify"
	"github.com/rollwright/waas/internal/ui/api"
)

// Deployment is one deploy of one service, as the endpoint receives it.
type Deployment struct {
	Environment string `json:"environment"`
	Service     string `json:"service"`
	ServiceType string `json:"service_type"`
	// Status is success or failure.
	Status string `json:"status"`
	// Outcome is what the deploy did: built, promoted or unchanged; ""
	// when it didn't get that far.
	Outcome  string `json:"outcome,omitempty"`
	Duration int    `json:"duration_seconds"`
	// Timestamp is when it was recorded, UTC to the microsecond, no zone.
	Timestamp string `json:"timestamp"`
	// Commit is the commit's first seven characters.
	Commit  string `json:"commit_hash"`
	Author  string `json:"commit_author"`
	Message string `json:"commit_message"`
	// RunURL is the CI run's page.
	RunURL   string `json:"run_url"`
	ImageTag string `json:"image_tag"`
	// RunID is the CI's id of the run.
	RunID       string `json:"run_id"`
	TriggeredBy string `json:"triggered_by"`
}

// Fill sets d from a deploy's result r (waas deploy --result), except the
// fields given already says are set: "service", "environment", "status",
// "image-tag", "duration" and "service-type". What the deploy did, its
// Outcome, always comes from r; an empty service type in r changes nothing.
func Fill(d *Deployment, r notify.Result, given func(field string) bool) {
	if !given("service") {
		d.Service = r.Service
	}
	if !given("environment") {
		d.Environment = r.Environment
	}
	if !given("status") {
		d.Status = r.Status
	}
	if !given("image-tag") {
		d.ImageTag = r.Tag
	}
	if !given("duration") {
		d.Duration = r.Duration
	}
	d.Outcome = r.Outcome
	if !given("service-type") && r.ServiceType != "" {
		d.ServiceType = r.ServiceType
	}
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
	Record(ctx context.Context, d Deployment) (Recorded, error)
}

// Recorded is what an endpoint answered a record with. URL, when it gives
// one, is where the deployment can be seen.
type Recorded struct {
	URL string `json:"url"`
}

var _ Recorder = API{}

// Endpoint is where deployments are recorded: the WaaS UI at uiURL (its
// api.Record), or url as it is, for a system of your own. One or the
// other: both is an error. Neither is "": nothing is recorded.
func Endpoint(uiURL, url string) (string, error) {
	switch {
	case uiURL != "" && url != "":
		return "", fmt.Errorf("the WaaS UI's URL and a metrics URL are both set: record to one, unset the other")
	case uiURL != "":
		return strings.TrimSuffix(uiURL, "/") + api.Record, nil
	}
	return url, nil
}

// API is the endpoint at URL (see Endpoint), signed in with Token: an API
// key or an OIDC token.
type API struct {
	URL, Token string
	// Client sends the request; nil is a client with a 30-second timeout.
	Client *http.Client
}

// Record POSTs d; any status but 2xx is an error holding the response. A
// JSON answer with a "url" is kept; any other answer is fine and gives none.
func (a API) Record(ctx context.Context, d Deployment) (Recorded, error) {
	var rec Recorded
	body, err := json.Marshal(d)
	if err != nil {
		return rec, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.URL, bytes.NewReader(body))
	if err != nil {
		return rec, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return rec, fmt.Errorf("recording the deployment: %w", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return rec, fmt.Errorf("recording the deployment: %s: %s", resp.Status, strings.TrimSpace(string(got[:min(len(got), 2048)])))
	}
	_ = json.Unmarshal(got, &rec)
	return rec, nil
}

// Link is where a recorded deployment d can be seen, or "" when nowhere:
// template, when set, filled from d ({service}, {environment}, {status},
// {image_tag}, {commit} and {run_id}, each escaped for a URL); else the URL
// the endpoint answered with; else, with the WaaS UI at uiURL, its page for
// d's service and environment.
func Link(template, uiURL string, r Recorded, d Deployment) string {
	switch {
	case template != "":
		return strings.NewReplacer(
			"{service}", url.QueryEscape(d.Service),
			"{environment}", url.QueryEscape(d.Environment),
			"{status}", url.QueryEscape(d.Status),
			"{image_tag}", url.QueryEscape(d.ImageTag),
			"{commit}", url.QueryEscape(d.Commit),
			"{run_id}", url.QueryEscape(d.RunID),
		).Replace(template)
	case r.URL != "":
		return r.URL
	case uiURL != "":
		q := url.Values{"environment": {d.Environment}, "service": {d.Service}}
		return strings.TrimSuffix(uiURL, "/") + "/?" + q.Encode()
	}
	return ""
}

// Package notify tells people how a run went: a Message, sent by a Notifier
// (a Slack incoming webhook). A run that deploys several services reports
// once for all of them: each service's deploy writes its Result, and Overall
// works out the run's status from them.
package notify

import (
	"context"
	"fmt"
	"strings"
)

// Statuses a run or a job ends in.
const (
	Success   = "success"
	Failure   = "failure"
	Cancelled = "cancelled"
	Skipped   = "skipped"
)

// Message is one notice.
type Message struct {
	// Title is what ran, such as Deployment.
	Title string
	// Status is success, failure, cancelled or skipped.
	Status      string
	Service     string
	Environment string
	// Services is each service's line, for a run that deployed several.
	Services []string
	// Actor is who started the run.
	Actor string
	// Commit is the commit, linked to CommitURL; RunURL is the run's page.
	// A URL "" is no link.
	Commit, CommitURL, RunURL string
	// Mention is who is called: @channel, @here, a user id, or "" for no one.
	Mention string
}

// Headline is the status with its mark: ✅ Deployment succeeded.
func (m Message) Headline() string {
	switch m.Status {
	case Success:
		return "✅ " + m.Title + " succeeded"
	case Failure:
		return "❌ " + m.Title + " failed"
	case Cancelled:
		return "🚫 " + m.Title + " cancelled"
	}
	return "⚠️ " + m.Title + " skipped"
}

// Text is the notice's body.
func (m Message) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s Notification\n\n", m.Title)
	if m.Service != "" {
		fmt.Fprintf(&b, "Service: %s\n", m.Service)
	}
	if m.Environment != "" {
		fmt.Fprintf(&b, "Environment: %s\n", m.Environment)
	}
	fmt.Fprintf(&b, "Status: %s\n", m.Headline())
	for _, s := range m.Services {
		fmt.Fprintf(&b, "• %s\n", s)
	}
	if m.Actor != "" {
		fmt.Fprintf(&b, "\nTriggered by: @%s\n", m.Actor)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Notifier sends a Message.
type Notifier interface {
	Notify(ctx context.Context, m Message) error
}

var (
	_ Notifier = Slack{}
	_ Notifier = None{}
)

// None sends nothing: no channel is set.
type None struct{}

func (None) Notify(context.Context, Message) error { return nil }

// Titles are the titles of the kinds of run WaaS's workflows notify about;
// any other kind is Workflow.
var Titles = map[string]string{
	"workload":             "Deployment",
	"image-security-scan":  "Image Security Scan",
	"static-code-analysis": "Static Code Analysis",
	"quality-gate":         "Quality Gate Report",
	"security-scan":        "Terraform Security Scan",
	"checkov":              "Checkov Scan",
	"terraform-apply":      "Terraform Apply",
}

// Title is kind's title.
func Title(kind string) string {
	if t, ok := Titles[kind]; ok {
		return t
	}
	return "Workflow"
}

// Normal is status as a Message's: success, failure and cancelled as they
// are, anything else skipped.
func Normal(status string) string {
	switch status {
	case Success, Failure, Cancelled:
		return status
	}
	return Skipped
}

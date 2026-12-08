package notify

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

// Slack posts to a Slack incoming webhook: the title and mention as the
// text, the body in an attachment colored by the status, with the commit and
// the run linked.
type Slack struct {
	Webhook string
	// Client sends the request; nil is a client with a 30-second timeout.
	Client *http.Client
}

type slackField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

type slackAttachment struct {
	Color  string       `json:"color"`
	Text   string       `json:"text"`
	Fields []slackField `json:"fields,omitempty"`
}

type slackPayload struct {
	Text        string            `json:"text"`
	Attachments []slackAttachment `json:"attachments"`
}

// Payload is m as the webhook takes it.
func (Slack) Payload(m Message) any {
	att := slackAttachment{Color: color(m.Status), Text: m.Text()}
	if m.Commit != "" {
		v := short(m.Commit)
		if m.CommitURL != "" {
			v = "<" + m.CommitURL + "|" + v + ">"
		}
		att.Fields = append(att.Fields, slackField{Title: "commit", Value: v, Short: true})
	}
	if m.RunURL != "" {
		att.Fields = append(att.Fields, slackField{Title: "workflow", Value: "<" + m.RunURL + "|run>", Short: true})
	}
	text := m.Headline()
	if at := mention(m.Mention); at != "" {
		text = at + " " + text
	}
	return slackPayload{Text: text, Attachments: []slackAttachment{att}}
}

// Notify posts m; any status but 2xx is an error.
func (s Slack) Notify(ctx context.Context, m Message) error {
	body, err := json.Marshal(s.Payload(m))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Webhook, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("slack: %w", redact(err, s.Webhook))
	}
	req.Header.Set("Content-Type", "application/json")
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("slack: %w", redact(err, s.Webhook))
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		got, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("slack: %s: %s", resp.Status, strings.TrimSpace(string(got)))
	}
	return nil
}

// redact keeps the webhook, which is its own secret, out of err.
func redact(err error, webhook string) error {
	if webhook == "" {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), webhook, "<webhook>"))
}

func color(status string) string {
	switch status {
	case Success:
		return "good"
	case Failure:
		return "danger"
	}
	return "warning"
}

// mention is who as Slack writes it: @channel, @here and @everyone as
// <!channel>, a user or group id (U…, W…, S…) as <@id>, anything else as
// given.
func mention(who string) string {
	who = strings.TrimSpace(who)
	bare := strings.TrimPrefix(who, "@")
	switch {
	case bare == "":
		return ""
	case bare == "channel" || bare == "here" || bare == "everyone":
		return "<!" + bare + ">"
	case strings.HasPrefix(bare, "S") && isID(bare):
		return "<!subteam^" + bare + ">"
	case isID(bare):
		return "<@" + bare + ">"
	}
	return who
}

// isID is s a Slack id: U, W or S and upper-case letters and digits.
func isID(s string) bool {
	if len(s) < 9 || !strings.ContainsRune("UWS", rune(s[0])) {
		return false
	}
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

package notify

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/notify"
)

// slack is a webhook keeping what it was sent.
func slack(t *testing.T) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		got = append(got, m)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func run(t *testing.T, args ...string) (outputs, log string, err error) {
	t.Helper()
	outFile := filepath.Join(t.TempDir(), "out")
	gh := ci.GitHub{Getenv: func(k string) string {
		return map[string]string{"GITHUB_SHA": "0bf6e22aaaa", "GITHUB_ACTOR": "dev", "GITHUB_RUN_ID": "77",
			"GITHUB_REPOSITORY": "acme/shop", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_OUTPUT": outFile}[k]
	}}
	var out bytes.Buffer
	cmd := Command(func() ci.Context { return gh })
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	err = cmd.Execute()
	raw, _ := os.ReadFile(outFile)
	return string(raw), out.String(), err
}

func text(m map[string]any) string {
	a := m["attachments"].([]any)[0].(map[string]any)
	return m["text"].(string) + "\n" + a["text"].(string)
}

func TestNotify_One(t *testing.T) {
	srv, got := slack(t)
	t.Setenv("SLACK_WEBHOOK_URL", srv.URL)
	outs, log, err := run(t, "--kind", "image-security-scan", "--status", "failure", "--mention", "@here")
	if err != nil || len(*got) != 1 || !strings.Contains(outs, "notification_sent<<") || !strings.Contains(outs, "\ntrue\n") {
		t.Fatalf("%v %s %s %v", err, outs, log, *got)
	}
	want := "<!here> ❌ Image Security Scan failed\nImage Security Scan Notification\n\nService: shop\nStatus: ❌ Image Security Scan failed\n\nTriggered by: @dev"
	if s := text((*got)[0]); s != want {
		t.Fatalf("got\n%s\nwant\n%s", s, want)
	}
}

func TestNotify_Results(t *testing.T) {
	srv, got := slack(t)
	dir := t.TempDir()
	for i, r := range []notify.Result{
		{Service: "api-staging", Environment: "staging", Outcome: "built", Status: "success", Image: "r/api:1"},
		{Service: "web-staging", Environment: "staging", Outcome: "unchanged", Status: "success"},
	} {
		sub := filepath.Join(dir, "waas-result-"+string(rune('a'+i)))
		_ = os.MkdirAll(sub, 0o755)
		if err := r.Write(filepath.Join(sub, "result.json")); err != nil {
			t.Fatal(err)
		}
	}
	_, log, err := run(t, "--kind", "workload", "--results", dir, "--status", "success", "--webhook", srv.URL)
	if err != nil || len(*got) != 1 {
		t.Fatalf("%v %s", err, log)
	}
	s := text((*got)[0])
	for _, part := range []string{"✅ Deployment succeeded", "Environment: staging", "• api-staging: built r/api:1", "• web-staging: unchanged"} {
		if !strings.Contains(s, part) {
			t.Errorf("no %q in\n%s", part, s)
		}
	}

	// Nothing changed and nothing failed: no notice, unless --always.
	same := t.TempDir()
	_ = notify.Result{Service: "web-staging", Environment: "staging", Outcome: "unchanged", Status: "success"}.Write(filepath.Join(same, "r.json"))
	outs, _, err := run(t, "--kind", "workload", "--results", same, "--status", "success", "--webhook", srv.URL)
	if err != nil || len(*got) != 1 || !strings.Contains(outs, "\nfalse\n") {
		t.Fatalf("quiet run sent: %v %s", err, outs)
	}
	// A service expected without a result failed before writing one.
	if _, _, err := run(t, "--kind", "workload", "--results", same, "--expect", "web-staging,api-staging", "--webhook", srv.URL); err != nil || len(*got) != 2 {
		t.Fatalf("expect: %v", err)
	}
	if s := text((*got)[1]); !strings.Contains(s, "❌ Deployment failed") || !strings.Contains(s, "• api-staging: ❌ failed") {
		t.Fatalf("%s", s)
	}
	*got = (*got)[:1]
	// The job failed though its results didn't say so: a deploy failed early.
	if _, _, err := run(t, "--kind", "workload", "--results", same, "--status", "failure", "--webhook", srv.URL); err != nil || len(*got) != 2 {
		t.Fatalf("job failure: %v", err)
	}
	if !strings.Contains(text((*got)[1]), "❌ Deployment failed") {
		t.Fatalf("%s", text((*got)[1]))
	}
}

func TestNotify_NoWebhook(t *testing.T) {
	t.Setenv("SLACK_WEBHOOK_URL", "")
	outs, log, err := run(t, "--status", "success")
	if err != nil || !strings.Contains(log, "no notice sent") || !strings.Contains(outs, "\nfalse\n") {
		t.Fatalf("%v %s %s", err, outs, log)
	}
}

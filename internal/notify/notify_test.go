package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	m := Message{Title: Title("workload"), Status: Success, Service: "shop", Environment: "staging", Actor: "dev",
		Services: []string{"api-staging: built x:1", "web-staging: unchanged"}}
	want := "Delivery Notification\n\nService: shop\nEnvironment: staging\nStatus: ✅ Delivery succeeded\n" +
		"• api-staging: built x:1\n• web-staging: unchanged\n\nTriggered by: @dev"
	if got := m.Text(); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestHeadlines(t *testing.T) {
	for status, want := range map[string]string{
		Success: "✅ Quality Gate Report succeeded", Failure: "❌ Quality Gate Report failed",
		Cancelled: "🚫 Quality Gate Report cancelled", Skipped: "⚠️ Quality Gate Report skipped",
	} {
		if got := (Message{Title: Title("quality-gate"), Status: status}).Headline(); got != want {
			t.Errorf("%s: %q", status, got)
		}
	}
	if Title("other") != "Workflow" || Normal("neutral") != Skipped || Normal(Failure) != Failure {
		t.Fatal("defaults")
	}
}

func TestMention(t *testing.T) {
	for in, want := range map[string]string{
		"@channel": "<!channel>", "here": "<!here>", "": "", "U012AB3CDE": "<@U012AB3CDE>",
		"@S0614TZR7": "<!subteam^S0614TZR7>", "<@U1>": "<@U1>", "ops team": "ops team",
	} {
		if got := mention(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestSlack(t *testing.T) {
	var got slackPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()
	m := Message{Title: "Delivery", Status: Failure, Mention: "@channel", Commit: "abcdef0123",
		CommitURL: "https://github.com/acme/shop/commit/abcdef0123", RunURL: "https://github.com/acme/shop/actions/runs/9"}
	if err := (Slack{Webhook: srv.URL}).Notify(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if got.Text != "<!channel> ❌ Delivery failed" || len(got.Attachments) != 1 {
		t.Fatalf("payload %+v", got)
	}
	a := got.Attachments[0]
	if a.Color != "danger" || a.Text != m.Text() || len(a.Fields) != 2 ||
		a.Fields[0].Value != "<https://github.com/acme/shop/commit/abcdef0123|abcdef0>" ||
		a.Fields[1].Value != "<https://github.com/acme/shop/actions/runs/9|open>" {
		t.Fatalf("attachment %+v", a)
	}
}

func TestSlackRefusedKeepsWebhookOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no_service", http.StatusNotFound)
	}))
	defer srv.Close()
	err := Slack{Webhook: srv.URL + "/services/T/B/secret"}.Notify(context.Background(), Message{})
	if err == nil || !strings.Contains(err.Error(), "no_service") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
	err = Slack{Webhook: "http://127.0.0.1:1/services/T/B/secret"}.Notify(context.Background(), Message{})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestOverall(t *testing.T) {
	built := Result{Service: "api-staging", Environment: "staging", Outcome: "built", Status: Success, Image: "r/api:1"}
	same := Result{Service: "web-staging", Environment: "staging", Outcome: "unchanged", Status: Success}
	failed := Result{Service: "job-staging", Environment: "staging", Outcome: "build-needed", Status: Failure}

	run := Overall([]Result{built, same}, Success)
	if run.Status != Success || !run.Changed || !run.Notify || run.Environment != "staging" ||
		strings.Join(run.Lines, "|") != "api-staging: built r/api:1|web-staging: unchanged" {
		t.Fatalf("%+v", run)
	}
	if run := Overall([]Result{same}, Success); run.Notify || run.Changed {
		t.Fatalf("nothing changed: %+v", run)
	}
	if run := Overall([]Result{same, failed}, Failure); run.Status != Failure || !run.Notify {
		t.Fatalf("a failure: %+v", run)
	}
	// A delivery that failed before writing its result: the job says so.
	if run := Overall([]Result{same}, Failure); run.Status != Failure || !run.Notify {
		t.Fatalf("job failed: %+v", run)
	}
	if run := Overall(nil, Cancelled); run.Status != Cancelled || !run.Notify || run.Environment != "" {
		t.Fatalf("cancelled: %+v", run)
	}
	mixed := Overall([]Result{built, {Service: "x", Environment: "production", Status: Success}}, "")
	if mixed.Environment != "" {
		t.Fatalf("two environments: %+v", mixed)
	}
}

func TestExpect(t *testing.T) {
	got := Expect([]Result{{Service: "b", Status: Success}}, []string{"a", "b"})
	if len(got) != 2 || got[0] != (Result{Service: "a", Status: Failure}) || Overall(got, "").Status != Failure {
		t.Fatalf("%+v", got)
	}
}

func TestReadWrite(t *testing.T) {
	dir := t.TempDir()
	for _, r := range []Result{{Service: "b", Status: Success}, {Service: "a", Status: Failure}} {
		sub := filepath.Join(dir, "waas-result-"+r.Service)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := r.Write(filepath.Join(sub, "result.json")); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Read(dir)
	if err != nil || len(got) != 2 || got[0].Service != "a" || got[1].Status != Success {
		t.Fatalf("%+v %v", got, err)
	}
	if rs, err := Read(filepath.Join(dir, "none")); err != nil || rs != nil {
		t.Fatalf("no directory: %v %v", rs, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("a bad file is an error")
	}
}

func TestResult_WriteMakesTheDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "results", "api.json")
	if err := (Result{Service: "api"}).Write(file); err != nil {
		t.Fatal(err)
	}
	if r, err := ReadOne(file); err != nil || r.Service != "api" {
		t.Errorf("%+v, %v", r, err)
	}
}

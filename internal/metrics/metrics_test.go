package metrics

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rollwright/waas/internal/notify"
)

func TestRecord(t *testing.T) {
	var got map[string]any
	var key, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, path = r.Header.Get("Authorization"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	d := Delivery{Environment: "staging", Service: "api-staging", ServiceType: "dotnet", Status: "success",
		Duration: 42, Timestamp: Stamp(time.Date(2026, 12, 8, 9, 30, 0, 1000, time.UTC)), Commit: Short("abcdef0123"),
		Author: "dev", Message: "Fix: \"quotes\"\nand lines", RunURL: "https://ci/run/9", ImageTag: "build-3-sha-abcdef0",
		RunID: "9", TriggeredBy: "dev"}
	rec, err := (API{URL: srv.URL + "/hooks/deliveries", Token: "k3y"}).Record(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if rec.URL != "" {
		t.Errorf("no answer, but a link %q", rec.URL)
	}
	if key != "Bearer k3y" || path != "/hooks/deliveries" {
		t.Fatalf("key %q path %q", key, path)
	}
	want := map[string]any{"environment": "staging", "service": "api-staging", "service_type": "dotnet",
		"status": "success", "duration_seconds": float64(42), "timestamp": "2026-12-08T09:30:00.000001",
		"commit_hash": "abcdef0", "commit_author": "dev", "commit_message": "Fix: \"quotes\"\nand lines",
		"run_url": "https://ci/run/9", "image_tag": "build-3-sha-abcdef0", "run_id": "9", "triggered_by": "dev"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("fields %v", got)
	}
}

func TestRecordRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := API{URL: srv.URL}.Record(context.Background(), Delivery{})
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("err = %v", err)
	}
}

func TestEndpoint(t *testing.T) {
	for _, c := range []struct {
		name, ui, url, want, err string
	}{
		{name: "neither", want: ""},
		{name: "the WaaS UI", ui: "https://waas.example/", want: "https://waas.example/api/record"},
		{name: "your own, as it is", url: "https://metrics.example/hooks/deliveries", want: "https://metrics.example/hooks/deliveries"},
		{name: "both", ui: "https://waas.example", url: "https://metrics.example/x", err: "both set"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Endpoint(c.ui, c.url)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("Endpoint = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// An endpoint that answers with a url gives the delivery's link; any other
// answer is fine.
func TestRecordAnswer(t *testing.T) {
	for answer, want := range map[string]string{
		`{"url":"https://metrics.example/d/7"}`: "https://metrics.example/d/7",
		`{"id":7}`:                              "",
		`thanks`:                                "",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(answer))
		}))
		rec, err := API{URL: srv.URL}.Record(context.Background(), Delivery{})
		srv.Close()
		if err != nil || rec.URL != want {
			t.Errorf("answer %s: %q, %v; want %q", answer, rec.URL, err, want)
		}
	}
}

func TestLink(t *testing.T) {
	d := Delivery{Service: "api shop", Environment: "staging", Status: "success", ImageTag: "build-3", Commit: "abcdef0", RunID: "9"}
	for _, c := range []struct {
		name, template, ui, answered, want string
	}{
		{name: "nothing to link", want: ""},
		{name: "the WaaS UI", ui: "https://waas.example/", want: "https://waas.example/?environment=staging&service=api+shop"},
		{name: "the endpoint's answer", ui: "https://waas.example", answered: "https://m.example/7", want: "https://m.example/7"},
		{name: "a template wins", ui: "https://waas.example", answered: "https://m.example/7",
			template: "https://g.example/d?s={service}&e={environment}&st={status}&t={image_tag}&c={commit}&r={run_id}",
			want:     "https://g.example/d?s=api+shop&e=staging&st=success&t=build-3&c=abcdef0&r=9"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Link(c.template, c.ui, Recorded{URL: c.answered}, d); got != c.want {
				t.Errorf("Link = %q, want %q", got, c.want)
			}
		})
	}
}

// Fill takes a delivery's result, but not over the fields given.
func TestFill(t *testing.T) {
	r := notify.Result{Service: "api-shop", Environment: "production", Outcome: "built", Status: "failure",
		Tag: "build-3", Duration: 61, ServiceType: "backend"}
	d := Delivery{Status: "success", ServiceType: "nx"}
	Fill(&d, r, func(f string) bool { return f == "status" })
	want := Delivery{Service: "api-shop", Environment: "production", Outcome: "built", Status: "success",
		ImageTag: "build-3", Duration: 61, ServiceType: "backend"}
	if d != want {
		t.Errorf("Fill:\n got %+v\nwant %+v", d, want)
	}
	d = Delivery{ServiceType: "nx"}
	Fill(&d, notify.Result{}, func(string) bool { return false })
	if d.ServiceType != "nx" {
		t.Errorf("an empty service type in the result changed it: %q", d.ServiceType)
	}
}

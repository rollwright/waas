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

	d := Deployment{Environment: "staging", Service: "api-staging", ServiceType: "dotnet", Status: "success",
		Duration: 42, Timestamp: Stamp(time.Date(2026, 12, 8, 9, 30, 0, 1000, time.UTC)), Commit: Short("abcdef0123"),
		Author: "dev", Message: "Fix: \"quotes\"\nand lines", RunURL: "https://ci/run/9", ImageTag: "build-3-sha-abcdef0",
		RunID: "9", TriggeredBy: "dev"}
	if err := (API{URL: srv.URL + "/hooks/deploys", Token: "k3y"}).Record(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if key != "Bearer k3y" || path != "/hooks/deploys" {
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
	err := API{URL: srv.URL}.Record(context.Background(), Deployment{})
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("err = %v", err)
	}
}

func TestEndpoint(t *testing.T) {
	for _, c := range []struct {
		name, ui, url, want, err string
	}{
		{name: "neither", want: ""},
		{name: "the WaaS UI", ui: "https://waas.example/", want: "https://waas.example/api/deployments"},
		{name: "your own, as it is", url: "https://metrics.example/hooks/deploys", want: "https://metrics.example/hooks/deploys"},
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

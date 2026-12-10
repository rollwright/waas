package secrets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/rollwright/waas/internal/ci"
)

func TestFrom_Apply(t *testing.T) {
	ctx, c := context.Background(), &ci.Plain{}
	if loaded, _, err := (From{}).Apply(ctx, c, []string{"NOPE"}, nil); err != nil || loaded != nil {
		t.Errorf("no source loads nothing: %v, %v", loaded, err)
	}
	if _, _, err := (From{Kind: "s3"}).Apply(ctx, c, nil, nil); err == nil {
		t.Error("an unknown source: no error")
	}

	t.Setenv("WAAS_T_TOKEN", "t")
	t.Setenv("WAAS_T_URL", "")
	loaded, where, err := (From{Kind: FromEnv}).Apply(ctx, c, []string{"WAAS_T_TOKEN"}, []string{"WAAS_T_URL"})
	if err != nil || len(loaded) != 1 || loaded[0] != "WAAS_T_TOKEN" || where != "the environment" {
		t.Errorf("env: %v from %q, %v", loaded, where, err)
	}
	if _, _, err := (From{Kind: FromEnv}).Apply(ctx, c, []string{"WAAS_T_URL"}, nil); err == nil {
		t.Error("a missing name: no error")
	}

	// A source's values become this process's environment.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"payload": map[string]string{"data": base64.StdEncoding.EncodeToString([]byte("k"))}})
	}))
	defer srv.Close()
	gcp := GCP{Project: "p", API: srv.URL, Client: srv.Client()}
	if _, _, err := (From{Kind: FromGCP, GCP: gcp}).Apply(ctx, c, []string{"WAAS_T_KEY"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Unsetenv("WAAS_T_KEY") })
	if os.Getenv("WAAS_T_KEY") != "k" {
		t.Errorf("WAAS_T_KEY = %q", os.Getenv("WAAS_T_KEY"))
	}
}

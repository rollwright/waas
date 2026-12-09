package secrets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	ctx := context.Background()
	env := Env{Getenv: func(k string) string { return map[string]string{"A": "1", "B": "2", "E": ""}[k] }}
	got, err := Load(ctx, env, "the environment", []string{"B", "A"}, nil)
	if err != nil || len(got) != 2 || got[0] != [2]string{"B", "2"} || got[1] != [2]string{"A", "1"} {
		t.Errorf("load: %v, %v", got, err)
	}
	// Optional names come after, when held; one held as well as named isn't repeated.
	got, err = Load(ctx, env, "the environment", []string{"B"}, []string{"Z", "A", "E", "B"})
	if err != nil || len(got) != 2 || got[0] != [2]string{"B", "2"} || got[1] != [2]string{"A", "1"} {
		t.Errorf("optional: %v, %v", got, err)
	}
	_, err = Load(ctx, env, "the environment", []string{"A", "Z", "E"}, []string{"Y"})
	var m *Missing
	if !errors.As(err, &m) || err.Error() != "the environment has no E, Z" {
		t.Errorf("missing: %v", err)
	}
}

// vault is a Vault answering a JWT login for role "deliver" with jwt "oidc",
// and the secret at secret/data/app (KV 2) and kv1/app (KV 1).
func vault(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/auth/jwt/login":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["role"] != "deliver" || in["jwt"] != "oidc" {
				write(http.StatusBadRequest, map[string]any{"errors": []string{"role or jwt wrong"}})
				return
			}
			write(http.StatusOK, map[string]any{"auth": map[string]string{"client_token": "s.tok"}})
		case r.Header.Get("X-Vault-Token") != "s.tok":
			write(http.StatusForbidden, map[string]any{"errors": []string{"permission denied"}})
		case r.URL.Path == "/v1/secret/data/app":
			write(http.StatusOK, map[string]any{"data": map[string]any{"data": map[string]any{"GIT_TOKEN": "g", "N": 1}, "metadata": map[string]any{}}})
		case r.URL.Path == "/v1/kv1/app":
			write(http.StatusOK, map[string]any{"data": map[string]any{"GIT_TOKEN": "g1"}})
		default:
			write(http.StatusNotFound, map[string]any{"errors": []string{}})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestVault(t *testing.T) {
	ctx := context.Background()
	srv := vault(t)
	oidc := func(context.Context) (string, error) { return "oidc", nil }

	v := Vault{Addr: srv.URL, Path: "secret/data/app", Role: "deliver", JWT: oidc}
	got, err := Load(ctx, v, "vault", []string{"GIT_TOKEN"}, nil)
	if err != nil || got[0][1] != "g" {
		t.Errorf("kv2 with jwt: %v, %v", got, err)
	}
	// A key that isn't a string is not held.
	if _, err := Load(ctx, v, "vault", []string{"N"}, nil); err == nil {
		t.Error("a number: held")
	}
	got, err = Load(ctx, Vault{Addr: srv.URL + "/", Path: "/kv1/app", Token: "s.tok"}, "vault", []string{"GIT_TOKEN"}, nil)
	if err != nil || got[0][1] != "g1" {
		t.Errorf("kv1 with a token: %v, %v", got, err)
	}

	for name, tc := range map[string]struct {
		v    Vault
		want string
	}{
		"bad role":   {Vault{Addr: srv.URL, Path: "secret/data/app", Role: "other", JWT: oidc}, "role or jwt wrong"},
		"bad token":  {Vault{Addr: srv.URL, Path: "secret/data/app", Token: "nope"}, "permission denied"},
		"no way in":  {Vault{Addr: srv.URL, Path: "secret/data/app"}, "give a token, or a role"},
		"no address": {Vault{Path: "p", Token: "t"}, "address and the secret path"},
		"no oidc":    {Vault{Addr: srv.URL, Path: "p", Role: "deliver", JWT: func(context.Context) (string, error) { return "", errors.New("no OIDC token") }}, "no OIDC token"},
	} {
		if _, err := tc.v.Get(ctx, []string{"GIT_TOKEN"}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v; want %q", name, err, tc.want)
		}
	}
}

func TestGCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/projects/p/secrets/GIT_TOKEN/versions/latest:access":
			_ = json.NewEncoder(w).Encode(map[string]any{"payload": map[string]string{"data": base64.StdEncoding.EncodeToString([]byte("g"))}})
		case "/v1/projects/p/secrets/DENIED/versions/latest:access":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer srv.Close()
	g := GCP{Project: "p", API: srv.URL, Client: srv.Client()}
	ctx := context.Background()
	got, err := Load(ctx, g, "gcp", []string{"GIT_TOKEN"}, nil)
	if err != nil || got[0][1] != "g" {
		t.Errorf("read: %v, %v", got, err)
	}
	if _, err := Load(ctx, g, "gcp", []string{"GIT_TOKEN", "NOPE"}, nil); err == nil || !strings.Contains(err.Error(), "NOPE") {
		t.Errorf("not held: %v", err)
	}
	if _, err := g.Get(ctx, []string{"DENIED"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("denied: %v", err)
	}
}

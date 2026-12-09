package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rollwright/waas/internal/ui/api"
	"github.com/rollwright/waas/internal/ui/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestCheck(t *testing.T) {
	err := Config{}.Check()
	assert.ErrorContains(t, err, "--keys-dir or --oidc-config is required")
	assert.NotContains(t, err.Error(), "database", "the database is optional")
	assert.NoError(t, Config{OIDCConfig: "/o"}.Check())
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{"": ":8080", "9090": ":9090", ":9090": ":9090", "127.0.0.1:9090": "127.0.0.1:9090"} {
		got, err := Address(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"x", "70000", "-1", "host:"} {
		_, err := Address(in)
		assert.Error(t, err, in)
	}
}

func TestRun_BadConfig(t *testing.T) {
	ctx := context.Background()
	assert.ErrorContains(t, Run(ctx, Config{}, quiet, nil), "required")

	err := Run(ctx, Config{KeysDir: filepath.Join(t.TempDir(), "none")}, quiet, nil)
	assert.ErrorContains(t, err, "reading the API keys")

	oidc := filepath.Join(t.TempDir(), "oidc.yaml")
	require.NoError(t, os.WriteFile(oidc, []byte("issuers: []\n"), 0o600))
	err = Run(ctx, Config{OIDCConfig: oidc}, quiet, nil)
	assert.ErrorContains(t, err, "no issuers")

	keys := t.TempDir()
	err = Run(ctx, Config{DatabaseURL: "postgres://nobody@127.0.0.1:1/x?connect_timeout=1", KeysDir: keys}, quiet, nil)
	assert.ErrorContains(t, err, "deployments table")

	login := filepath.Join(t.TempDir(), "login.yaml")
	require.NoError(t, os.WriteFile(login, []byte("url: https://w\nproviders: []\n"), 0o600))
	err = Run(ctx, Config{KeysDir: keys, LoginConfig: login}, quiet, nil)
	assert.ErrorContains(t, err, "no providers")
	err = Run(ctx, Config{KeysDir: keys, LoginConfig: login, SessionKey: "short"}, quiet, nil)
	assert.ErrorContains(t, err, "shorter than 32 bytes")

	err = Run(ctx, Config{KeysDir: keys, Port: "x"}, quiet, nil)
	assert.ErrorContains(t, err, "a number from 1 to 65535")
}

// The UI serves until it is stopped: a key records, the list shows it.
func TestRun_Serves(t *testing.T) {
	keys := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(keys, "ci"), []byte("s3cret\n"), 0o600))
	ctx, cancel := context.WithCancel(context.Background())
	addr := make(chan string, 1)
	done := make(chan error, 1)
	var logs bytes.Buffer
	go func() {
		done <- Run(ctx, Config{KeysDir: keys, Port: "127.0.0.1:0"},
			slog.New(slog.NewJSONHandler(&logs, nil)), func(a string) { addr <- a })
	}()
	var base string
	select {
	case a := <-addr:
		base = "http://" + a
	case err := <-done:
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		t.Fatal("not serving")
	}

	req, _ := http.NewRequest("POST", base+api.Record,
		strings.NewReader(`{"service":"api","environment":"staging","status":"success"}`))
	req.Header.Set("Authorization", "Bearer s3cret")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusCreated, resp.StatusCode)

	resp, err = http.Get(base + api.Deployments)
	require.NoError(t, err)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Contains(t, string(b), `"written_by":"key:ci"`)

	cancel()
	require.NoError(t, <-done)
	assert.NotContains(t, logs.String(), "s3cret")
}

// Without a database, deployments are kept in memory, and the log says they
// won't last.
func TestOpenMemory(t *testing.T) {
	var logged strings.Builder
	st, closeStore, err := open(context.Background(), "", slog.New(slog.NewTextHandler(&logged, nil)))
	require.NoError(t, err)
	defer closeStore()
	assert.IsType(t, &store.Memory{}, st)
	assert.Contains(t, logged.String(), "set --database-url to keep them")
}

// Without a session key, sessions are signed with a random one, and the log
// says they won't last.
func TestSignIn_RandomKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "login.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`url: https://waas.example.com
providers:
  - {name: github, type: github, clientID: id, clientSecretEnv: WAAS_TEST_GH, orgs: [acme]}
`), 0o600))
	t.Setenv("WAAS_TEST_GH", "s")
	var logged strings.Builder
	l, err := signIn(Config{LoginConfig: path}, slog.New(slog.NewTextHandler(&logged, nil)))
	require.NoError(t, err)
	require.NotNil(t, l)
	assert.Contains(t, logged.String(), "set WAAS_UI_SESSION_KEY")

	l, err = signIn(Config{}, quiet)
	assert.NoError(t, err)
	assert.Nil(t, l, "no configuration: reading stays open")
}

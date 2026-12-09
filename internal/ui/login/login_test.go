package login

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rollwright/waas/internal/ui/api"
)

var key = []byte(strings.Repeat("k", 32))

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// fakeOIDC is an OpenID Connect provider: discovery, keys, and a token
// endpoint that checks PKCE and signs an ID token with claims.
type fakeOIDC struct {
	*httptest.Server
	signer    jose.Signer
	clientID  string
	claims    map[string]any
	nonce     string // the one the ID token carries
	challenge string // the PKCE challenge sent to sign in
}

func newFakeOIDC(t *testing.T, clientID string) *fakeOIDC {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwk := jose.JSONWebKey{Key: k, KeyID: "k1", Algorithm: string(jose.RS256), Use: "sig"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jwk}, nil)
	require.NoError(t, err)
	f := &fakeOIDC{signer: signer, clientID: clientID}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": f.URL, "jwks_uri": f.URL + "/keys",
			"authorization_endpoint": f.URL + "/authorize", "token_endpoint": f.URL + "/token",
			"id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk.Public()}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		std := jwt.Claims{Issuer: f.URL, Audience: jwt.Audience{f.clientID}, Subject: "42",
			Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute)), IssuedAt: jwt.NewNumericDate(time.Now())}
		raw, err := jwt.Signed(f.signer).Claims(std).Claims(map[string]any{"nonce": f.nonce}).Claims(f.claims).Serialize()
		require.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": raw})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// fakeGitHub is GitHub's OAuth and API, for someone in orgs and teams.
func fakeGitHub(t *testing.T, user string, orgs []string, teams map[string]string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "gho", "token_type": "bearer"})
	})
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer gho" {
				http.Error(w, "", http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/v3/user", authed(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"login": user})
	}))
	mux.HandleFunc("GET /api/v3/user/orgs", authed(func(w http.ResponseWriter, _ *http.Request) {
		var out []map[string]any
		for _, o := range orgs {
			out = append(out, map[string]any{"login": o})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	mux.HandleFunc("GET /api/v3/user/teams", authed(func(w http.ResponseWriter, _ *http.Request) {
		var out []map[string]any
		for slug, org := range teams {
			out = append(out, map[string]any{"slug": slug, "organization": map[string]any{"login": org}})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// served is l's routes, with a guarded page at /read.
func served(l *Login) http.Handler {
	mux := http.NewServeMux()
	l.Register(mux, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux.HandleFunc("GET /read", l.Guard(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("read")) }))
	return mux
}

func do(h http.Handler, method, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func cookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// signIn starts signing in with provider, lets before see where it was
// sent, and comes back with code: the callback's response.
func signIn(t *testing.T, h http.Handler, provider, to string, before func(sent url.Values)) *httptest.ResponseRecorder {
	t.Helper()
	start := do(h, http.MethodGet, api.SignIn+provider+"?to="+url.QueryEscape(to))
	require.Equal(t, http.StatusFound, start.Code, start.Body.String())
	sent, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	q := sent.Query()
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.NotEmpty(t, q.Get("code_challenge"))
	assert.NotEmpty(t, q.Get("nonce"))
	if before != nil {
		before(q)
	}
	pend := cookie(start, pendingCookie)
	require.NotNil(t, pend)
	assert.True(t, pend.HttpOnly)
	assert.Equal(t, api.Callback, pend.Path)
	return do(h, http.MethodGet, api.Callback+provider+"?code=c&state="+url.QueryEscape(q.Get("state")), pend)
}

func TestOIDC_SignIn(t *testing.T) {
	f := newFakeOIDC(t, "waas")
	l, err := New(Config{URL: "https://waas.example.com", Providers: []ProviderConfig{{
		Name: "gitlab", Title: "GitLab", Type: "oidc", ClientID: "waas", ClientSecretEnv: "GL",
		Issuer: f.URL, Claims: map[string][]string{"groups": {"platform"}},
	}}}, key, env(map[string]string{"GL": "s"}))
	require.NoError(t, err)
	assert.Equal(t, []Provider{{Name: "gitlab", Title: "GitLab"}}, l.Providers())
	h := served(l)

	sendBack := func(q url.Values) { f.nonce, f.challenge = q.Get("nonce"), q.Get("code_challenge") }

	t.Run("a member reads", func(t *testing.T) {
		f.claims = map[string]any{"preferred_username": "ada", "groups": []string{"dev", "platform"}}
		back := signIn(t, h, "gitlab", "/?environment=staging", sendBack)
		require.Equal(t, http.StatusFound, back.Code, back.Body.String())
		assert.Equal(t, "/?environment=staging", back.Header().Get("Location"))
		s := cookie(back, sessionCookie)
		require.NotNil(t, s)
		assert.True(t, s.HttpOnly)
		assert.True(t, s.Secure)
		assert.Equal(t, http.SameSiteLaxMode, s.SameSite)
		assert.Equal(t, 12*3600, s.MaxAge)
		assert.Equal(t, "read", do(h, http.MethodGet, "/read", s).Body.String())
	})
	t.Run("others don't", func(t *testing.T) {
		f.claims = map[string]any{"preferred_username": "eve", "groups": []string{"dev"}}
		back := signIn(t, h, "gitlab", "/", sendBack)
		assert.Equal(t, http.StatusForbidden, back.Code)
		assert.Contains(t, back.Body.String(), "eve: groups isn't one of platform")
		assert.Nil(t, cookie(back, sessionCookie))
	})
	t.Run("another nonce", func(t *testing.T) {
		f.claims = map[string]any{"preferred_username": "ada", "groups": []string{"platform"}}
		back := signIn(t, h, "gitlab", "/", func(q url.Values) { sendBack(q); f.nonce = "replayed" })
		assert.Equal(t, http.StatusForbidden, back.Code)
		assert.Contains(t, back.Body.String(), "nonce")
	})
	t.Run("another verifier", func(t *testing.T) {
		back := signIn(t, h, "gitlab", "/", func(q url.Values) { sendBack(q); f.challenge = "stolen" })
		assert.Equal(t, http.StatusBadGateway, back.Code)
	})
}

func TestGitHub_SignIn(t *testing.T) {
	gh := fakeGitHub(t, "ada", []string{"Acme"}, map[string]string{"platform": "labs"})
	for _, tc := range []struct {
		name        string
		orgs, teams []string
		want        int
	}{
		{"in the org, any case", []string{"acme"}, nil, http.StatusFound},
		{"in the team", nil, []string{"labs/platform"}, http.StatusFound},
		{"in neither", []string{"other"}, []string{"labs/web"}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := New(Config{URL: "http://localhost:8080", Providers: []ProviderConfig{{
				Name: "github", Type: "github", ClientID: "id", ClientSecretEnv: "GH", URL: gh.URL,
				Orgs: tc.orgs, Teams: tc.teams,
			}}}, key, env(map[string]string{"GH": "s"}))
			require.NoError(t, err)
			back := signIn(t, served(l), "github", "/", nil)
			require.Equal(t, tc.want, back.Code, back.Body.String())
			if tc.want == http.StatusFound {
				s := cookie(back, sessionCookie)
				require.NotNil(t, s)
				assert.False(t, s.Secure, "served on http")
				se, ok := l.Session(withCookie(s))
				require.True(t, ok)
				assert.Equal(t, Session{User: "ada", Provider: "github", Expires: se.Expires}, se)
			}
		})
	}
}

func withCookie(c *http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(c)
	return r
}

func gitHubLogin(t *testing.T) *Login {
	t.Helper()
	l, err := New(Config{URL: "https://waas.example.com", SessionHours: 2, Providers: []ProviderConfig{{
		Name: "github", Type: "github", ClientID: "id", ClientSecretEnv: "GH", Orgs: []string{"acme"},
	}}}, key, env(map[string]string{"GH": "s"}))
	require.NoError(t, err)
	return l
}

func TestCallback_Refused(t *testing.T) {
	l := gitHubLogin(t)
	h := served(l)
	start := do(h, http.MethodGet, api.SignIn+"github")
	pend := cookie(start, pendingCookie)
	sent, _ := url.Parse(start.Header().Get("Location"))
	state := sent.Query().Get("state")

	for name, w := range map[string]*httptest.ResponseRecorder{
		"no sign-in under way": do(h, http.MethodGet, api.Callback+"github?code=c&state="+state),
		"another state":        do(h, http.MethodGet, api.Callback+"github?code=c&state=forged", pend),
		"the provider refused": do(h, http.MethodGet, api.Callback+"github?error=access_denied&state="+state, pend),
		"another provider":     do(h, http.MethodGet, api.Callback+"gitlab?code=c&state="+state, pend),
	} {
		t.Run(name, func(t *testing.T) {
			assert.GreaterOrEqual(t, w.Code, 400)
			assert.Nil(t, cookie(w, sessionCookie))
		})
	}
	t.Run("expired", func(t *testing.T) {
		l.now = func() time.Time { return time.Now().Add(pendingFor + time.Second) }
		defer func() { l.now = nil }()
		w := do(h, http.MethodGet, api.Callback+"github?code=c&state="+state, pend)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "expired")
	})
	t.Run("no such provider", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, do(h, http.MethodGet, api.SignIn+"gitlab").Code)
	})
}

func TestSessions(t *testing.T) {
	l := gitHubLogin(t)
	now := time.Now()
	value, err := l.sessions.sign(Session{User: "ada", Provider: "github", Expires: now.Add(time.Hour).Unix()})
	require.NoError(t, err)
	c := &http.Cookie{Name: sessionCookie, Value: value}

	_, ok := l.Session(withCookie(c))
	assert.True(t, ok)

	body, sig, _ := strings.Cut(value, ".")
	forged, _ := json.Marshal(Session{User: "eve", Provider: "github", Expires: now.Add(time.Hour).Unix()})
	other := sessions{key: []byte(strings.Repeat("x", 32))}
	otherValue, _ := other.sign(Session{User: "ada", Provider: "github", Expires: now.Add(time.Hour).Unix()})
	for name, v := range map[string]string{
		"changed":        base64.RawURLEncoding.EncodeToString(forged) + "." + sig,
		"another key":    otherValue,
		"unsigned":       body,
		"not ours":       "abc",
		"bad signature":  body + ".!!",
		"empty":          "",
		"signature only": "." + sig,
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := l.Session(withCookie(&http.Cookie{Name: sessionCookie, Value: v}))
			assert.False(t, ok)
		})
	}
	t.Run("expired", func(t *testing.T) {
		l.now = func() time.Time { return now.Add(time.Hour) }
		defer func() { l.now = nil }()
		_, ok := l.Session(withCookie(c))
		assert.False(t, ok)
	})
	t.Run("a provider no longer configured", func(t *testing.T) {
		v, _ := l.sessions.sign(Session{User: "ada", Provider: "gitlab", Expires: now.Add(time.Hour).Unix()})
		_, ok := l.Session(withCookie(&http.Cookie{Name: sessionCookie, Value: v}))
		assert.False(t, ok)
	})
	t.Run("a pending sign-in isn't a session", func(t *testing.T) {
		v, _ := l.sessions.sign(pending{Provider: "github", Expires: now.Add(time.Hour).Unix()})
		_, ok := l.Session(withCookie(&http.Cookie{Name: sessionCookie, Value: v}))
		assert.False(t, ok, "signed for a sign-in, not a session")
	})
}

func TestGuardAndSignOut(t *testing.T) {
	l := gitHubLogin(t)
	h := served(l)
	w := do(h, http.MethodGet, "/read")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.JSONEq(t, `{"error":"sign in to read","login":true}`, w.Body.String())

	out := do(h, http.MethodPost, api.SignOut)
	assert.Equal(t, http.StatusNoContent, out.Code)
	c := cookie(out, sessionCookie)
	require.NotNil(t, c)
	assert.Equal(t, -1, c.MaxAge)
	assert.Equal(t, http.StatusMethodNotAllowed, do(h, http.MethodGet, api.SignOut).Code)
}

func TestReturnTo(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "/",
		"/?environment=prod":     "/?environment=prod",
		"https://evil.example":   "/",
		"//evil.example":         "/",
		"/\\evil.example":        "/",
		"javascript:alert(1)":    "/",
		"/deployments?service=a": "/deployments?service=a",
	} {
		assert.Equal(t, want, returnTo(in), in)
	}
}

func TestNew_Checks(t *testing.T) {
	_, err := New(Config{Providers: []ProviderConfig{
		{Name: "GitHub", Type: "github", ClientSecretEnv: "UNSET"},
		{Name: "gitlab", Type: "oidc", ClientID: "id", ClientSecretEnv: "SET", Claims: map[string][]string{"groups": nil}},
		{Name: "gitlab", Type: "oidc", ClientID: "id", ClientSecretEnv: "SET", Issuer: "https://gitlab.com"},
		{Name: "ldap", Type: "ldap", ClientID: "id", ClientSecretEnv: "SET"},
		{Name: "github", Type: "github", ClientID: "id", ClientSecretEnv: "SET", Teams: []string{"acme"}},
	}, SessionHours: -1}, []byte("short"), env(map[string]string{"SET": "s"}))
	require.Error(t, err)
	for _, want := range []string{
		"url is required",
		"shorter than 32 bytes",
		"sessionHours is negative",
		"provider 1 (GitHub): name is required",
		`"UNSET" isn't`,
		"clientID is required",
		"orgs or teams is required",
		"provider 2 (gitlab): issuer is required; claim groups lists no values",
		"provider 3 (gitlab): claims is required",
		`provider 4 (ldap): type "ldap": github or oidc`,
		`team "acme": org/team-slug`,
	} {
		assert.Contains(t, err.Error(), want)
	}

	_, err = New(Config{URL: "https://w"}, key, env(nil))
	assert.ErrorContains(t, err, "no providers")
}

func TestNew_Duplicate(t *testing.T) {
	p := ProviderConfig{Name: "github", Type: "github", ClientID: "id", ClientSecretEnv: "GH", Orgs: []string{"acme"}}
	_, err := New(Config{URL: "https://w", Providers: []ProviderConfig{p, p}}, key, env(map[string]string{"GH": "s"}))
	assert.ErrorContains(t, err, "provider 2 (github): listed twice")
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "login.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
url: https://waas.example.com/
providers:
  - name: github
    title: GitHub
    type: github
    clientID: id
    clientSecretEnv: WAAS_TEST_GH_SECRET
    orgs: [acme]
`), 0o600))
	t.Setenv("WAAS_TEST_GH_SECRET", "s")
	l, err := Load(path, key)
	require.NoError(t, err)
	assert.Equal(t, "https://waas.example.com", l.base)
	assert.Equal(t, 12*time.Hour, l.lifetime)
	oc, _ := l.byName["github"].config(t.Context())
	assert.Equal(t, "https://waas.example.com/auth/callback/github", oc.RedirectURL)
	assert.Equal(t, "https://github.com/login/oauth/authorize", oc.Endpoint.AuthURL)

	require.NoError(t, os.WriteFile(path, []byte("url: https://w\nprovider: []\n"), 0o600))
	_, err = Load(path, key)
	assert.ErrorContains(t, err, `unknown field "provider"`)
}

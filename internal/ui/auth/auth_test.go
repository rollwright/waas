package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// key is a request sending k as its bearer.
func key(k string) *http.Request { return request("Authorization", "Bearer "+k) }

func request(header, value string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, api.Record, nil)
	if header != "" {
		r.Header.Set(header, value)
	}
	return r
}

// keyDir writes each name=key as a file, the way a Secret mounts: the
// files are links into a hidden ..data directory.
func keyDir(t *testing.T, keys map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	data := filepath.Join(dir, "..data")
	require.NoError(t, os.Mkdir(data, 0o755))
	for name, key := range keys {
		require.NoError(t, os.WriteFile(filepath.Join(data, name), []byte(key+"\n"), 0o600))
		require.NoError(t, os.Symlink(filepath.Join("..data", name), filepath.Join(dir, name)))
	}
	return dir
}

// A key is known by its name; an unknown one, or one from a file since
// removed, is refused.
func TestKeys(t *testing.T) {
	dir := keyDir(t, map[string]string{"acme-delivers": "k-1", "gitlab-acme": "k-2"})
	k, err := LoadKeys(dir)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"acme-delivers", "gitlab-acme"}, k.Names())

	id, err := k.Authenticate(key("k-2"))
	require.NoError(t, err)
	assert.Equal(t, "key:gitlab-acme", id.Name)

	_, err = k.Authenticate(key("k-3"))
	assert.ErrorContains(t, err, "unknown API key")

	// Revoked: the file goes, and the next read drops it.
	require.NoError(t, os.Remove(filepath.Join(dir, "gitlab-acme")))
	k.Every = time.Nanosecond
	_, err = k.Authenticate(key("k-2"))
	assert.ErrorContains(t, err, "unknown API key")
}

func TestLoadKeys_Missing(t *testing.T) {
	_, err := LoadKeys(filepath.Join(t.TempDir(), "none"))
	assert.ErrorContains(t, err, "reading the API keys")
}

// A directory that can't be read later keeps the keys read before.
func TestKeys_KeptWhenUnreadable(t *testing.T) {
	dir := keyDir(t, map[string]string{"ci": "k"})
	k, err := LoadKeys(dir)
	require.NoError(t, err)
	k.Dir, k.Every = filepath.Join(dir, "gone"), time.Nanosecond
	id, err := k.Authenticate(key("k"))
	require.NoError(t, err)
	assert.Equal(t, "key:ci", id.Name)
}

// fakeIssuer is an OIDC issuer: discovery, its keys, and tokens it signs.
type fakeIssuer struct {
	*httptest.Server
	signer jose.Signer
}

func newIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwk := jose.JSONWebKey{Key: key, KeyID: "k1", Algorithm: string(jose.RS256), Use: "sig"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jwk}, nil)
	require.NoError(t, err)
	is := &fakeIssuer{signer: signer}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": is.URL, "jwks_uri": is.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk.Public()}})
	})
	is.Server = httptest.NewServer(mux)
	t.Cleanup(is.Close)
	return is
}

func (is *fakeIssuer) token(t *testing.T, aud string, claims map[string]any) string {
	t.Helper()
	std := jwt.Claims{Issuer: is.URL, Audience: jwt.Audience{aud}, Subject: "repo:acme/api:ref:refs/heads/main",
		Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute)), IssuedAt: jwt.NewNumericDate(time.Now())}
	raw, err := jwt.Signed(is.signer).Claims(std).Claims(claims).Serialize()
	require.NoError(t, err)
	return raw
}

func TestOIDC(t *testing.T) {
	gh := newIssuer(t)
	o, err := NewOIDC(OIDCConfig{Issuers: []Issuer{{Name: "github", URL: gh.URL, Audience: "waas-ui",
		Claims: map[string][]string{"repository_owner": {"acme", "acme-labs"}}}}})
	require.NoError(t, err)
	bearer := func(tok string) *http.Request { return request("Authorization", "Bearer "+tok) }

	id, err := o.Authenticate(bearer(gh.token(t, "waas-ui", map[string]any{"repository_owner": "acme", "repository": "acme/api"})))
	require.NoError(t, err)
	assert.Equal(t, "github:acme/api", id.Name)

	for name, tc := range map[string]struct{ tok, err string }{
		"another owner": {gh.token(t, "waas-ui", map[string]any{"repository_owner": "evil"}), `repository_owner is "evil"`},
		"no owner":      {gh.token(t, "waas-ui", nil), `repository_owner is ""`},
		"another aud":   {gh.token(t, "sigstore", map[string]any{"repository_owner": "acme"}), "audience"},
		"not a JWT":     {"abc", "not a JWT"},
		"forged":        {forge(t, gh), "the token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := o.Authenticate(bearer(tc.tok))
			assert.ErrorContains(t, err, tc.err)
		})
	}

	// Another issuer, even a real one, is not trusted.
	other := newIssuer(t)
	_, err = o.Authenticate(bearer(other.token(t, "waas-ui", map[string]any{"repository_owner": "acme"})))
	assert.ErrorContains(t, err, "not trusted")
}

// forge is a token of is whose payload is swapped for another's, keeping
// the first's signature: an owner the signer never vouched for.
func forge(t *testing.T, is *fakeIssuer) string {
	signed := strings.Split(is.token(t, "waas-ui", map[string]any{"repository_owner": "evil"}), ".")
	wanted := strings.Split(is.token(t, "waas-ui", map[string]any{"repository_owner": "acme"}), ".")
	return signed[0] + "." + wanted[1] + "." + signed[2]
}

func TestNewOIDC_Checks(t *testing.T) {
	_, err := NewOIDC(OIDCConfig{})
	assert.ErrorContains(t, err, "no issuers")

	_, err = NewOIDC(OIDCConfig{Issuers: []Issuer{
		{Name: "github", URL: "https://a", Audience: "x"},
		{URL: "https://b", Audience: "x", Claims: map[string][]string{"a": {"b"}}},
		{Name: "gitlab", URL: "https://c", Audience: "x", Claims: map[string][]string{"namespace_path": nil}},
	}})
	assert.ErrorContains(t, err, "claims is required")
	assert.ErrorContains(t, err, "name is required")
	assert.ErrorContains(t, err, "claim namespace_path lists no values")
}

func TestLoadOIDC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oidc.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`issuers:
  - name: gitlab
    url: https://gitlab.example.com
    audience: https://waas.example.com
    claims: { namespace_path: [acme] }
`), 0o600))
	o, err := LoadOIDC(path)
	require.NoError(t, err)
	assert.Contains(t, o.issuers, "https://gitlab.example.com")

	require.NoError(t, os.WriteFile(path, []byte("issuers: []\nextra: 1\n"), 0o600))
	_, err = LoadOIDC(path)
	assert.ErrorContains(t, err, "extra")
}

// One header for both: a key is tried first, then a JWT is verified as a
// token.
func TestEither(t *testing.T) {
	k, err := LoadKeys(keyDir(t, map[string]string{"ci": "k"}))
	require.NoError(t, err)
	gh := newIssuer(t)
	o, err := NewOIDC(OIDCConfig{Issuers: []Issuer{{Name: "github", URL: gh.URL, Audience: "waas-ui",
		Claims: map[string][]string{"repository_owner": {"acme"}}}}})
	require.NoError(t, err)
	both := Either{Keys: k, Tokens: o}
	tok := gh.token(t, "waas-ui", map[string]any{"repository_owner": "acme", "repository": "acme/api"})

	id, err := both.Authenticate(key("k"))
	require.NoError(t, err)
	assert.Equal(t, "key:ci", id.Name)
	id, err = both.Authenticate(key(tok))
	require.NoError(t, err)
	assert.Equal(t, "github:acme/api", id.Name)

	_, err = both.Authenticate(key("nope"))
	assert.ErrorContains(t, err, "unknown API key")
	_, err = both.Authenticate(request("", ""))
	assert.ErrorIs(t, err, ErrNoCredentials)
	_, err = both.Authenticate(request("Authorization", "Basic abc"))
	assert.ErrorIs(t, err, ErrNoCredentials)
	_, err = Either{Keys: k}.Authenticate(key(tok))
	assert.ErrorContains(t, err, "OIDC tokens are not accepted")
	_, err = Either{Tokens: o}.Authenticate(key("k"))
	assert.ErrorContains(t, err, "API keys are not accepted")
}

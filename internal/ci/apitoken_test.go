package ci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The key wins; then the token given; then one the CI issues, for waas-ui
// unless another audience is asked for.
func TestApiToken(t *testing.T) {
	var audience string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audience = r.URL.Query().Get("audience")
		_, _ = w.Write([]byte(`{"value":"issued"}`))
	}))
	defer srv.Close()
	gh := GitHub{Getenv: func(k string) string {
		return map[string]string{"ACTIONS_ID_TOKEN_REQUEST_URL": srv.URL + "/?x=1", "ACTIONS_ID_TOKEN_REQUEST_TOKEN": "req"}[k]
	}}
	ctx := context.Background()
	for _, tc := range []struct{ key, given, audience, want, wantAudience string }{
		{"k", "g", "", "k", ""},
		{"", "g", "", "g", ""},
		{"", "", "", "issued", DefaultAPIAudience},
		{"", "", "other", "issued", "other"},
	} {
		audience = ""
		got, err := ApiToken(ctx, gh, tc.key, tc.given, tc.audience)
		if err != nil || got != tc.want || audience != tc.wantAudience {
			t.Errorf("%+v: got %q, audience %q, err %v", tc, got, audience, err)
		}
	}
	if _, err := ApiToken(ctx, GitHub{Getenv: func(string) string { return "" }}, "", "", ""); err == nil {
		t.Error("no key and no token: no error")
	}
}

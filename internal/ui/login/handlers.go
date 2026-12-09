package login

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/rollwright/waas/internal/ui/api"
)

const (
	// sessionCookie holds a Session.
	sessionCookie = "waas_session"
	// pendingCookie holds a sign-in under way, for pendingFor.
	pendingCookie = "waas_login"
	pendingFor    = 10 * time.Minute
)

// Register adds signing in, its callback, and signing out to mux.
func (l *Login) Register(mux *http.ServeMux, log *slog.Logger) {
	mux.HandleFunc("GET "+api.SignIn+"{provider}", l.start)
	mux.HandleFunc("GET "+api.Callback+"{provider}", func(w http.ResponseWriter, r *http.Request) { l.callback(w, r, log) })
	mux.HandleFunc("POST "+api.SignOut, l.signOut)
}

// Session is r's session, if it holds a valid one from a provider still
// configured.
func (l *Login) Session(r *http.Request) (Session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return Session{}, false
	}
	var s Session
	if l.sessions.open(c.Value, l.clock(), &s) != nil || l.byName[s.Provider] == nil {
		return Session{}, false
	}
	return s, true
}

// Guard lets through requests with a session; the rest are told, as JSON,
// to sign in.
func (l *Login) Guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := l.Session(r); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "sign in to read", "login": true})
			return
		}
		h(w, r)
	}
}

// start sends people to the provider, remembering in a cookie what must
// come back: the state, the PKCE verifier and the nonce.
func (l *Login) start(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("provider")
	p := l.byName[name]
	if p == nil {
		http.Error(w, "no such provider: "+name, http.StatusNotFound)
		return
	}
	oc, err := p.config(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	pd := pending{
		Provider: name,
		State:    random(),
		Verifier: oauth2.GenerateVerifier(),
		Nonce:    random(),
		To:       returnTo(r.URL.Query().Get("to")),
		Expires:  l.clock().Add(pendingFor).Unix(),
	}
	value, err := l.sessions.sign(pd)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, l.cookie(pendingCookie, value, api.Callback, pendingFor))
	http.Redirect(w, r, oc.AuthCodeURL(pd.State,
		oauth2.S256ChallengeOption(pd.Verifier),
		oauth2.SetAuthURLParam("nonce", pd.Nonce)), http.StatusFound)
}

// callback takes people back from the provider: their code is exchanged,
// who they are checked, and their session set.
func (l *Login) callback(w http.ResponseWriter, r *http.Request, log *slog.Logger) {
	name := r.PathValue("provider")
	p := l.byName[name]
	if p == nil {
		http.Error(w, "no such provider: "+name, http.StatusNotFound)
		return
	}
	fail := func(status int, why string) {
		log.Warn("sign-in refused", "provider", name, "why", why)
		http.Error(w, why+"\n\nSign in again: "+l.base+"/", status)
	}
	var pd pending
	c, err := r.Cookie(pendingCookie)
	if err != nil || l.sessions.open(c.Value, l.clock(), &pd) != nil || pd.Provider != name {
		fail(http.StatusBadRequest, "the sign-in expired or was started elsewhere")
		return
	}
	http.SetCookie(w, l.cookie(pendingCookie, "", api.Callback, -1))
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		fail(http.StatusForbidden, "the provider said "+e+": "+q.Get("error_description"))
		return
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(pd.State)) != 1 {
		fail(http.StatusBadRequest, "the sign-in's state doesn't match")
		return
	}
	oc, err := p.config(r.Context())
	if err != nil {
		fail(http.StatusBadGateway, err.Error())
		return
	}
	tok, err := oc.Exchange(r.Context(), q.Get("code"), oauth2.VerifierOption(pd.Verifier))
	if err != nil {
		fail(http.StatusBadGateway, "exchanging the code: "+err.Error())
		return
	}
	user, err := p.identify(r.Context(), tok, pd.Nonce)
	if err != nil {
		fail(http.StatusForbidden, err.Error())
		return
	}
	value, err := l.sessions.sign(Session{User: user, Provider: name, Expires: l.clock().Add(l.lifetime).Unix()})
	if err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, l.cookie(sessionCookie, value, "/", l.lifetime))
	log.Info("signed in", "provider", name, "user", user)
	http.Redirect(w, r, pd.To, http.StatusFound)
}

// signOut ends the session.
func (l *Login) signOut(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, l.cookie(sessionCookie, "", "/", -1))
	w.WriteHeader(http.StatusNoContent)
}

// cookie is one of ours; a negative age removes it.
func (l *Login) cookie(name, value, path string, age time.Duration) *http.Cookie {
	c := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		HttpOnly: true,
		Secure:   l.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(age / time.Second),
	}
	if age < 0 {
		c.MaxAge = -1
	}
	return c
}

// returnTo is where to go once signed in: to, if it's a path on the UI, or
// its start.
func returnTo(to string) string {
	if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.HasPrefix(to, "/\\") {
		return "/"
	}
	return to
}

func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

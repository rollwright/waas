package login

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// sessions signs and checks cookie values: base64(JSON).base64(HMAC-SHA256).
// The signature covers what the value is for, so a pending sign-in, which
// anyone can have signed, is never taken for a session.
type sessions struct {
	key []byte
}

// errBadCookie is a cookie that isn't one of ours, was changed, or expired.
var errBadCookie = errors.New("not a valid session")

// Session is a signed-in reader.
type Session struct {
	User     string `json:"u"`
	Provider string `json:"p"`
	// Expires is when it ends, in Unix seconds.
	Expires int64 `json:"e"`
}

// pending is a sign-in under way: what the provider must send back.
type pending struct {
	Provider string `json:"p"`
	State    string `json:"s"`
	Verifier string `json:"v"`
	Nonce    string `json:"n"`
	// To is where to go once signed in.
	To      string `json:"t"`
	Expires int64  `json:"e"`
}

// value is what can be signed: a Session or a pending sign-in.
type value interface {
	// purpose is what the value is for, signed with it.
	purpose() string
	expires() int64
}

func (s sessions) sign(v value) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(b)
	return body + "." + base64.RawURLEncoding.EncodeToString(s.mac(v.purpose(), body)), nil
}

// open checks raw's signature, for v's purpose, and expiry, and decodes it
// into v.
func (s sessions) open(raw string, now time.Time, v value) error {
	body, sig, ok := strings.Cut(raw, ".")
	if !ok {
		return errBadCookie
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(v.purpose(), body)) {
		return errBadCookie
	}
	b, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || json.Unmarshal(b, v) != nil {
		return errBadCookie
	}
	if now.Unix() >= v.expires() {
		return errBadCookie
	}
	return nil
}

func (s sessions) mac(purpose, body string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(purpose + "\x00" + body))
	return m.Sum(nil)
}

var (
	_ value = Session{}
	_ value = pending{}
)

func (Session) purpose() string  { return sessionCookie }
func (s Session) expires() int64 { return s.Expires }
func (pending) purpose() string  { return pendingCookie }
func (p pending) expires() int64 { return p.Expires }

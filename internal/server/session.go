package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The two signed cookies docgate sets. Each signature covers the cookie's purpose too, so the
// value of one is never accepted as the other.
const (
	sessionCookie = "docgate_session"
	loginCookie   = "docgate_login"
)

var errBadCookie = errors.New("cookie is invalid or expired")

// session is what the session cookie carries: who logged in and until when. Avatar is the
// profile picture GitHub reported at the login; cookies from before docgate kept it lack it.
type session struct {
	ID      int64  `json:"id"`
	Login   string `json:"login"`
	Avatar  string `json:"avatar,omitempty"`
	Expires int64  `json:"exp"`
}

// pendingLogin is what the short-lived login cookie carries between /_auth/login and the
// return from GitHub.
type pendingLogin struct {
	State    string `json:"state"`
	Verifier string `json:"verifier"`
	Next     string `json:"next"`
	Expires  int64  `json:"exp"`
}

// signer seals values into cookies with HMAC-SHA256 over SESSION_SECRET.
type signer struct {
	key []byte
}

// seal encodes v as <payload>.<mac>, both base64url without padding.
func (s signer) seal(purpose string, v any) (string, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("seal %s: %w", purpose, err)
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	return p + "." + base64.RawURLEncoding.EncodeToString(s.mac(purpose, p)), nil
}

// open checks the signature of a sealed value and decodes it into v.
func (s signer) open(purpose, sealed string, v any) error {
	p, m, ok := strings.Cut(sealed, ".")
	if !ok {
		return errBadCookie
	}
	got, err := base64.RawURLEncoding.DecodeString(m)
	if err != nil || !hmac.Equal(got, s.mac(purpose, p)) {
		return errBadCookie
	}
	payload, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return errBadCookie
	}
	if err := json.Unmarshal(payload, v); err != nil {
		return errBadCookie
	}
	return nil
}

func (s signer) mac(purpose, payload string) []byte {
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte(purpose))
	h.Write([]byte{0})
	h.Write([]byte(payload))
	return h.Sum(nil)
}

func expired(unix int64, now time.Time) bool {
	return !now.Before(time.Unix(unix, 0))
}

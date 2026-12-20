package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/cheorges/docgate/internal/config"
)

// account is a GitHub account as GET /user reports it.
type account struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// grant is what GitHub remembers about a code it handed out.
type grant struct {
	user        account
	challenge   string
	redirectURI string
}

// fakeGitHub stands in for github.com and api.github.com, following GitHub's documented OAuth
// web flow: the authorize page sends the browser back with code and state, the token
// endpoint answers JSON (a refused code is status 200 with an "error" field), and GET /user
// answers for a bearer token.
type fakeGitHub struct {
	URL string

	clientID, clientSecret, callbackURL string

	mu        sync.Mutex
	signedIn  account
	refuse    bool
	grants    map[string]grant
	tokens    map[string]account
	verifiers []string
}

func newFakeGitHub(t *testing.T, cfg config.Config) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{
		clientID:     cfg.GitHubClientID,
		clientSecret: cfg.GitHubClientSecret,
		callbackURL:  cfg.OAuthCallbackURL,
		grants:       map[string]grant{},
		tokens:       map[string]account{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login/oauth/authorize", g.authorize)
	mux.HandleFunc("POST /login/oauth/access_token", g.accessToken)
	mux.HandleFunc("GET /user", g.user)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	g.URL = srv.URL
	return g
}

// SignIn sets who is logged in at GitHub when the browser arrives at the authorize page.
func (g *fakeGitHub) SignIn(a account) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.signedIn = a
}

// RefuseCodes makes the token endpoint refuse every code, as for an expired one.
func (g *fakeGitHub) RefuseCodes() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refuse = true
}

func (g *fakeGitHub) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != g.clientID || q.Get("redirect_uri") != g.callbackURL ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		http.Error(w, "bad authorize request: "+r.URL.RawQuery, http.StatusBadRequest)
		return
	}
	g.mu.Lock()
	code := randomString()
	g.grants[code] = grant{user: g.signedIn, challenge: q.Get("code_challenge"), redirectURI: q.Get("redirect_uri")}
	g.mu.Unlock()

	back := url.Values{"code": {code}, "state": {q.Get("state")}}
	http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
}

func (g *fakeGitHub) accessToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.verifiers = append(g.verifiers, r.PostForm.Get("code_verifier"))
	code := r.PostForm.Get("code")
	gr, ok := g.grants[code]
	delete(g.grants, code) // a code works once
	verifier := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if g.refuse || !ok ||
		r.Header.Get("Accept") != "application/json" ||
		r.PostForm.Get("client_id") != g.clientID ||
		r.PostForm.Get("client_secret") != g.clientSecret ||
		r.PostForm.Get("redirect_uri") != gr.redirectURI ||
		base64.RawURLEncoding.EncodeToString(verifier[:]) != gr.challenge {
		writeJSON(w, http.StatusOK, map[string]string{"error": "bad_verification_code", "error_description": "The code passed is incorrect or expired."})
		return
	}
	token := randomString()
	g.tokens[token] = gr.user
	writeJSON(w, http.StatusOK, map[string]string{"access_token": token, "token_type": "bearer", "scope": ""})
}

func (g *fakeGitHub) user(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	g.mu.Lock()
	a, ok := g.tokens[token]
	g.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	u := map[string]any{"login": a.Login, "id": a.ID, "type": "User"}
	if a.AvatarURL != "" {
		u["avatar_url"] = a.AvatarURL
	}
	writeJSON(w, http.StatusOK, u)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// A failed write reaches docgate as a broken answer, which the test under way reports.
	_ = json.NewEncoder(w).Encode(v)
}

func randomString() string {
	b := make([]byte, 16)
	rand.Read(b) // crypto/rand.Read never fails; it crashes the program instead.
	return base64.RawURLEncoding.EncodeToString(b)
}

// Tokens returns every access token the fake handed out.
func (g *fakeGitHub) Tokens() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, 0, len(g.tokens))
	for tok := range g.tokens {
		out = append(out, tok)
	}
	return out
}

// Verifiers returns every PKCE verifier docgate sent to the token endpoint.
func (g *fakeGitHub) Verifiers() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.verifiers...)
}

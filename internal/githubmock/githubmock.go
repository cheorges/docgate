// Package githubmock stands in for GitHub's OAuth login, for the local demo: the authorize
// page offers a few demo accounts instead of asking for a password, and the token and user
// endpoints answer like GitHub's. It follows GitHub's documented web flow with PKCE, so
// docgate's login runs through it unchanged.
package githubmock

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// Account is a demo account as GET /user reports it, with a note for the choice page.
type Account struct {
	ID    int64
	Login string
	Note  string
}

// Mock is the stand-in. Its zero value is not usable; build it with New.
type Mock struct {
	clientID, clientSecret, callbackURL string
	accounts                            []Account

	mu     sync.Mutex
	grants map[string]grant
	tokens map[string]Account
}

// grant is what the mock remembers about a code it handed out.
type grant struct {
	account     Account
	challenge   string
	redirectURI string
}

// New returns a mock that accepts the given OAuth app and offers the accounts.
func New(clientID, clientSecret, callbackURL string, accounts []Account) *Mock {
	return &Mock{
		clientID:     clientID,
		clientSecret: clientSecret,
		callbackURL:  callbackURL,
		accounts:     accounts,
		grants:       map[string]grant{},
		tokens:       map[string]Account{},
	}
}

// Handler serves GitHub's login and API addresses docgate uses.
func (m *Mock) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login/oauth/authorize", m.authorize)
	mux.HandleFunc("POST /login/oauth/authorize", m.choose)
	mux.HandleFunc("POST /login/oauth/access_token", m.accessToken)
	mux.HandleFunc("GET /user", m.user)
	mux.HandleFunc("GET /avatars/{id}", m.avatar)
	return mux
}

// authorize checks the request as GitHub does and shows the accounts to sign in as.
func (m *Mock) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if problem := m.checkAuthorize(q); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = choosePage.Execute(w, struct { // the status is sent; a failed write has no one left to tell
		Accounts []Account
		Query    url.Values
	}{m.accounts, q})
}

func (m *Mock) checkAuthorize(q url.Values) string {
	switch {
	case q.Get("client_id") != m.clientID:
		return "unknown client_id"
	case q.Get("redirect_uri") != m.callbackURL:
		return "redirect_uri does not match the app's callback URL"
	case q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		return "PKCE with S256 is required"
	case q.Get("state") == "":
		return "state is required"
	}
	return ""
}

// choose signs in as the chosen account and sends the browser back with a code.
func (m *Mock) choose(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	q := r.PostForm
	if problem := m.checkAuthorize(q); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	id, _ := strconv.ParseInt(q.Get("account"), 10, 64)
	var chosen *Account
	for i := range m.accounts {
		if m.accounts[i].ID == id {
			chosen = &m.accounts[i]
		}
	}
	if chosen == nil {
		http.Error(w, "unknown account", http.StatusBadRequest)
		return
	}
	code := randomString()
	m.mu.Lock()
	m.grants[code] = grant{account: *chosen, challenge: q.Get("code_challenge"), redirectURI: q.Get("redirect_uri")}
	m.mu.Unlock()
	back := url.Values{"code": {code}, "state": {q.Get("state")}}
	http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
}

// accessToken trades a code for a token. Like GitHub, it reports a refused code with status
// 200 and an "error" field.
func (m *Mock) accessToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	f := r.PostForm
	m.mu.Lock()
	defer m.mu.Unlock()
	code := f.Get("code")
	g, ok := m.grants[code]
	delete(m.grants, code) // a code works once
	verifier := sha256.Sum256([]byte(f.Get("code_verifier")))
	if !ok || f.Get("client_id") != m.clientID || f.Get("client_secret") != m.clientSecret ||
		f.Get("redirect_uri") != g.redirectURI || base64.RawURLEncoding.EncodeToString(verifier[:]) != g.challenge {
		writeJSON(w, http.StatusOK, map[string]string{"error": "bad_verification_code", "error_description": "The code passed is incorrect or expired."})
		return
	}
	token := randomString()
	m.tokens[token] = g.account
	writeJSON(w, http.StatusOK, map[string]string{"access_token": token, "token_type": "bearer", "scope": ""})
}

func (m *Mock) user(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	m.mu.Lock()
	a, ok := m.tokens[token]
	m.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	// GitHub reports the address of the profile picture; the mock serves its own, so the demo
	// shows no picture of a real GitHub account. Browser and docgate both reach the mock at the
	// host docgate asked.
	picture := fmt.Sprintf("http://%s/avatars/%d", r.Host, a.ID)
	writeJSON(w, http.StatusOK, map[string]any{"login": a.Login, "id": a.ID, "type": "User", "avatar_url": picture})
}

// avatar serves the profile picture of a demo account: its first letter on a coloured disc.
func (m *Mock) avatar(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	for i, a := range m.accounts {
		if a.ID != id {
			continue
		}
		colours := []string{"#c2410c", "#0f766e", "#7c3aed", "#b45309"}
		letter := "?"
		if a.Login != "" {
			letter = strings.ToUpper(a.Login[:1])
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=3600")
		fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="32" fill="%s"/>`+
			`<text x="32" y="43" text-anchor="middle" font-family="sans-serif" font-size="30" font-weight="700" fill="#fff">%s</text></svg>`,
			colours[i%len(colours)], template.HTMLEscapeString(letter))
		return
	}
	http.NotFound(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the status is sent; a failed write has no one left to tell
}

func randomString() string {
	b := make([]byte, 16)
	rand.Read(b) // crypto/rand.Read never fails; it crashes the program instead.
	return base64.RawURLEncoding.EncodeToString(b)
}

var choosePage = template.Must(template.New("choose").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sign in · GitHub mock</title>
<style>
:root { color-scheme: light; }
body { font-family: system-ui, sans-serif; max-width: 30rem; margin: 4rem auto; padding: 0 1rem; line-height: 1.5; }
.banner { background: #fff4d6; border: 1px solid #e8c252; border-radius: .4rem; padding: .5rem .75rem; font-size: .9rem; }
h1 { font-size: 1.5rem; margin: 1.5rem 0 .25rem; }
p { color: #57606a; margin: 0 0 1.5rem; }
form { margin: .75rem 0; }
button { width: 100%; font: inherit; text-align: left; padding: .75rem 1rem; border: 1px solid #d0d7de;
         border-radius: .4rem; background: #f6f8fa; cursor: pointer; }
button:hover { background: #eaeef2; }
.login { font-weight: 600; }
.note { display: block; color: #57606a; font-size: .9rem; }
</style>
</head>
<body>
<div class="banner">GitHub mock for the docgate demo. This is not GitHub; no password is asked.</div>
<h1>Sign in to continue to docgate</h1>
<p>Choose the demo account to sign in as.</p>
{{range .Accounts}}{{$id := .ID}}<form method="post" action="/login/oauth/authorize">
{{range $name, $values := $.Query}}{{range $values}}<input type="hidden" name="{{$name}}" value="{{.}}">
{{end}}{{end}}<input type="hidden" name="account" value="{{$id}}">
<button type="submit"><span class="login">{{.Login}}</span> <span class="note">{{.Note}} · account number {{.ID}}</span></button>
</form>
{{end}}</body>
</html>
`))

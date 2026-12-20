package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cheorges/docgate/internal/site"
)

const (
	// loginTTL bounds how long the trip to GitHub and back may take.
	loginTTL = 10 * time.Minute
	// gitHubTimeout bounds each call docgate makes to GitHub during a callback.
	gitHubTimeout = 10 * time.Second
	// maxGitHubResponse caps what docgate reads from a GitHub answer.
	maxGitHubResponse = 1 << 20
)

// errGitHub marks a failure on GitHub's side of the login: an unreachable endpoint, an
// answer docgate cannot read, or a code GitHub refuses.
var errGitHub = errors.New("github login failed")

// auth runs the GitHub login and guards the private areas.
type auth struct {
	s       *server
	github  GitHubEndpoints
	client  *http.Client
	signer  signer
	now     func() time.Time
	allowed map[int64]bool
}

func newAuth(s *server, deps Deps) *auth {
	allowed := make(map[int64]bool, len(s.cfg.AllowedUsers))
	for _, u := range s.cfg.AllowedUsers {
		allowed[u.ID] = true
	}
	return &auth{
		s:       s,
		github:  deps.GitHub,
		client:  &http.Client{Timeout: gitHubTimeout},
		signer:  signer{key: s.cfg.SessionSecret},
		now:     deps.Now,
		allowed: allowed,
	}
}

func (a *auth) routes(r *routes) {
	r.handle("GET /_auth/login", a.login)
	r.handle("GET /_auth/callback", a.callback)
	r.handle("GET /_auth/logout", a.logout)
	r.handle("GET /_auth/me", a.me)
	r.handle("GET /{slug}/private", a.requireSession(a.s.redirectToArea(site.Private)))
	r.handle("GET /{slug}/private/{path...}", a.requireSession(a.servePrivate))
}

// requireSession lets a request through only with a valid session of an account that is
// still allowed. Everyone else goes to the login, whatever the path and whether the slug
// exists, so the private area does not reveal which branches there are.
func (a *auth) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Every answer about a private address stays out of shared caches, redirects included;
		// served files set their own, still private, value.
		w.Header().Set("Cache-Control", "private, no-cache")
		if _, ok := a.session(r); !ok {
			http.Redirect(w, r, loginPath(r.URL.RequestURI()), http.StatusFound)
			return
		}
		next(w, r)
	}
}

func (a *auth) session(r *http.Request) (session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return session{}, false
	}
	var sess session
	if err := a.signer.open(sessionCookie, c.Value, &sess); err != nil {
		return session{}, false
	}
	if expired(sess.Expires, a.now()) || !a.allowed[sess.ID] {
		return session{}, false
	}
	return sess, true
}

// me tells a page of the private part who is logged in, for a user menu. Without a valid
// session it answers 401 instead of sending to the login: the caller is a script on a page,
// not a reader. docgate sends no CORS headers, so only its own pages can read the answer.
func (a *auth) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sess, ok := a.session(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	avatar := sess.Avatar
	if avatar == "" {
		// GitHub serves the profile picture of every account at its number, without a token.
		avatar = fmt.Sprintf("https://avatars.githubusercontent.com/u/%d", sess.ID)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{ // a failed write has no one left to tell
		"id":         sess.ID,
		"login":      sess.Login,
		"avatar_url": avatar,
	})
}

// pictureURL keeps the profile picture address GitHub reported if a page can show it as an
// image: https, or http on the local machine, as the GitHub mock of the demo serves it. Anything
// else gives "", and /_auth/me falls back to GitHub's address for the account number.
func pictureURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return ""
	}
	if u.Scheme == "https" || u.Scheme == "http" && isLoopback(u.Hostname()) {
		return u.String()
	}
	return ""
}

func (a *auth) servePrivate(w http.ResponseWriter, r *http.Request) {
	a.s.serveArea(w, r, site.Private)
}

// login starts the OAuth web flow: it remembers state, PKCE verifier and the page to return
// to in a short-lived signed cookie and sends the browser to GitHub.
func (a *auth) login(w http.ResponseWriter, r *http.Request) {
	pending := pendingLogin{
		State:    randomToken(),
		Verifier: randomToken(),
		Next:     safeNext(r.URL.Query().Get("next")),
		Expires:  a.now().Add(loginTTL).Unix(),
	}
	value, err := a.signer.seal(loginCookie, pending)
	if err != nil {
		a.s.log.Error("seal login cookie", "error", err.Error())
		http.Error(w, "login failed", http.StatusInternalServerError)
		return
	}
	setCookie(w, loginCookie, value, "/_auth/", loginTTL)

	challenge := sha256.Sum256([]byte(pending.Verifier))
	q := url.Values{
		"client_id":             {a.s.cfg.GitHubClientID},
		"redirect_uri":          {a.s.cfg.OAuthCallbackURL},
		"state":                 {pending.State},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	// GitHub signs a known browser in again without asking. Someone refused with one account
	// asks for the account picker to try another.
	if r.URL.Query().Get("account") == "select" {
		q.Set("prompt", "select_account")
	}
	http.Redirect(w, r, a.github.WebURL+"/login/oauth/authorize?"+q.Encode(), http.StatusFound)
}

// callback finishes the flow. Only the account number GitHub reports for the token decides;
// the login name is shown and logged, never compared.
func (a *auth) callback(w http.ResponseWriter, r *http.Request) {
	pending, ok := a.pendingLogin(r)
	setCookie(w, loginCookie, "", "/_auth/", -1)
	retry := func(status int, title, text string) {
		renderPage(w, status, page{Title: title, Text: text, Link: loginPath(pending.Next), LinkText: "Try again"})
	}
	q := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(pending.State)) != 1 {
		a.s.log.Warn("login", "result", "rejected", "reason", "state missing, expired or wrong")
		retry(http.StatusBadRequest, "Login failed", "The login could not be verified or took too long.")
		return
	}
	code := q.Get("code")
	if code == "" {
		a.s.log.Info("login", "result", "cancelled", "reason", "github sent no code")
		retry(http.StatusBadRequest, "Login not completed", "GitHub did not confirm the login.")
		return
	}

	user, err := a.gitHubUser(r.Context(), code, pending.Verifier)
	if err != nil {
		a.s.log.Error("login", "result", "failed", "error", err.Error())
		retry(http.StatusBadGateway, "Login failed", "GitHub could not confirm the login.")
		return
	}
	if !a.allowed[user.ID] {
		a.s.log.Warn("login", "result", "refused", "github_id", user.ID, "github_login", user.Login)
		writeRefused(w, user, pending.Next)
		return
	}

	value, err := a.signer.seal(sessionCookie, session{
		ID:      user.ID,
		Login:   user.Login,
		Avatar:  pictureURL(user.AvatarURL),
		Expires: a.now().Add(a.s.cfg.SessionTTL).Unix(),
	})
	if err != nil {
		a.s.log.Error("seal session cookie", "error", err.Error())
		http.Error(w, "login failed", http.StatusInternalServerError)
		return
	}
	setCookie(w, sessionCookie, value, "/", a.s.cfg.SessionTTL)
	a.s.log.Info("login", "result", "allowed", "github_id", user.ID, "github_login", user.Login)
	http.Redirect(w, r, safeNext(pending.Next), http.StatusFound)
}

func (a *auth) pendingLogin(r *http.Request) (pendingLogin, bool) {
	var p pendingLogin
	c, err := r.Cookie(loginCookie)
	if err != nil {
		return pendingLogin{Next: "/"}, false
	}
	if err := a.signer.open(loginCookie, c.Value, &p); err != nil || expired(p.Expires, a.now()) {
		return pendingLogin{Next: "/"}, false
	}
	return p, true
}

func (a *auth) logout(w http.ResponseWriter, r *http.Request) {
	setCookie(w, sessionCookie, "", "/", -1)
	http.Redirect(w, r, "/", http.StatusFound)
}

// setCookie sets one of docgate's cookies for ttl; a negative ttl removes it.
func setCookie(w http.ResponseWriter, name, value, path string, ttl time.Duration) {
	maxAge := -1
	if ttl > 0 {
		maxAge = int(ttl / time.Second)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

func loginPath(next string) string {
	return "/_auth/login?next=" + url.QueryEscape(next)
}

func writeRefused(w http.ResponseWriter, user gitHubUser, next string) {
	renderPage(w, http.StatusForbidden, page{
		Title:      "No access",
		Text:       "This GitHub account is not allowed to read the private documentation.",
		Link:       "/_auth/logout",
		LinkText:   "Log out",
		Account:    &user,
		SwitchLink: "/_auth/login?account=select&next=" + url.QueryEscape(next),
	})
}

// gitHubUser is the account GitHub reports for a token.
type gitHubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

// gitHubUser trades the code for a token and asks GitHub whose token it is.
func (a *auth) gitHubUser(ctx context.Context, code, verifier string) (gitHubUser, error) {
	form := url.Values{
		"client_id":     {a.s.cfg.GitHubClientID},
		"client_secret": {a.s.cfg.GitHubClientSecret},
		"code":          {code},
		"redirect_uri":  {a.s.cfg.OAuthCallbackURL},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.github.WebURL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return gitHubUser{}, fmt.Errorf("token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	// GitHub reports a refused code with status 200 and an "error" field.
	var token struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := a.callJSON(req, &token); err != nil {
		return gitHubUser{}, fmt.Errorf("exchange code: %w", err)
	}
	if token.AccessToken == "" {
		return gitHubUser{}, fmt.Errorf("exchange code: %w: %q", errGitHub, token.Error)
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, a.github.APIURL+"/user", nil)
	if err != nil {
		return gitHubUser{}, fmt.Errorf("user request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	var user gitHubUser
	if err := a.callJSON(req, &user); err != nil {
		return gitHubUser{}, fmt.Errorf("fetch user: %w", err)
	}
	if user.ID <= 0 {
		return gitHubUser{}, fmt.Errorf("fetch user: %w: no account number", errGitHub)
	}
	return user, nil
}

func (a *auth) callJSON(req *http.Request, v any) error {
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", errGitHub, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", errGitHub, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxGitHubResponse)).Decode(v); err != nil {
		return fmt.Errorf("%w: decode answer: %w", errGitHub, err)
	}
	return nil
}

// safeNext returns next if it is a path on this host, otherwise "/". A browser reads "//x"
// and "/\x" as another host, so both are refused.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || strings.ContainsAny(next, "\r\n\t") {
		return "/"
	}
	return next
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b) // crypto/rand.Read never fails; it crashes the program instead.
	return base64.RawURLEncoding.EncodeToString(b)
}

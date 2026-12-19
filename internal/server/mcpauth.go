package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Lifetimes and limits of the MCP sign-in.
const (
	mcpAccessTTL     = time.Hour
	mcpCodeTTL       = 60 * time.Second
	mcpConsentTTL    = 10 * time.Minute
	clientDocTTL     = time.Hour
	clientDocTimeout = 5 * time.Second
	maxClientDoc     = 64 << 10
)

// Purposes of the values mcpAuth signs; a value sealed for one is never accepted as another.
const (
	mcpAccessPurpose  = "mcp-access"
	mcpRefreshPurpose = "mcp-refresh"
	mcpConsentPurpose = "mcp-consent"
)

// mcpToken is what an access or refresh token carries.
type mcpToken struct {
	ID       int64  `json:"id"`
	Client   string `json:"client"`
	Resource string `json:"aud"`
	Expires  int64  `json:"exp"`
	// Serial tells refresh tokens apart, so a used one can be refused.
	Serial string `json:"jti,omitempty"`
	// LoginEnds is when the sign-in ends; refreshing never moves it.
	LoginEnds int64 `json:"login_exp,omitempty"`
}

// issuedCode is an authorization code waiting to be traded for tokens.
type issuedCode struct {
	ID          int64
	Client      string
	RedirectURI string
	Challenge   string
	Expires     time.Time
}

// mcpAuth lets MCP clients sign in with the GitHub login, so their requests may read the
// private area. docgate is its own OAuth authorization server: it issues and checks its own
// tokens and never hands out the GitHub token.
type mcpAuth struct {
	a        *auth
	issuer   string
	resource string
	clients  *clientDocs

	mu    sync.Mutex
	codes map[string]issuedCode
	// spent holds the serials of used refresh tokens until those tokens expire.
	spent map[string]int64
}

func newMCPAuth(a *auth, deps Deps) *mcpAuth {
	return &mcpAuth{
		a:        a,
		issuer:   a.s.cfg.PublicURL,
		resource: a.s.cfg.PublicURL + "/_mcp",
		clients:  newClientDocs(a.s.cfg.MCPClients, deps.HTTPClient, a.now),
		codes:    map[string]issuedCode{},
		spent:    map[string]int64{},
	}
}

func (m *mcpAuth) routes(r *routes) {
	r.handle("GET /.well-known/oauth-protected-resource", m.resourceMetadata)
	r.handle("GET /.well-known/oauth-protected-resource/_mcp", m.resourceMetadata)
	r.handle("GET /.well-known/oauth-authorization-server", m.serverMetadata)
	r.handle("GET /_mcp/authorize", m.authorize)
	r.handle("POST /_mcp/authorize", m.consent)
	r.handle("POST /_mcp/token", m.issueTokens)
}

func (m *mcpAuth) resourceMetadata(w http.ResponseWriter, _ *http.Request) {
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"resource":                 m.resource,
		"authorization_servers":    []string{m.issuer},
		"bearer_methods_supported": []string{"header"},
	})
}

func (m *mcpAuth) serverMetadata(w http.ResponseWriter, _ *http.Request) {
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         m.issuer,
		"authorization_endpoint":                         m.issuer + "/_mcp/authorize",
		"token_endpoint":                                 m.issuer + "/_mcp/token",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// challenge writes the header that tells a client where to sign in, and that its token is no
// longer good if it sent one.
func (m *mcpAuth) challenge(w http.ResponseWriter, r *http.Request) {
	value := fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/_mcp"`, m.issuer)
	if _, state := m.token(r); state == tokenInvalid {
		value += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", value)
}

// tokenState says whether a request carries an access token and whether it is good.
type tokenState int

const (
	tokenNone tokenState = iota
	tokenValid
	tokenInvalid
)

// token checks the access token on the request: signed by docgate for this server, not
// expired, of an account and a client that are still allowed.
func (m *mcpAuth) token(r *http.Request) (int64, tokenState) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return 0, tokenNone
	}
	var t mcpToken
	if err := m.a.signer.open(mcpAccessPurpose, raw, &t); err != nil {
		return 0, tokenInvalid
	}
	if t.Resource != m.resource || expired(t.Expires, m.a.now()) || !m.a.allowed[t.ID] || !m.clientAllowed(t.Client) {
		return 0, tokenInvalid
	}
	return t.ID, tokenValid
}

// caller returns the account of a valid access token on the request.
func (m *mcpAuth) caller(r *http.Request) (int64, bool) {
	id, state := m.token(r)
	return id, state == tokenValid
}

func (m *mcpAuth) clientAllowed(clientID string) bool {
	return slices.Contains(m.a.s.cfg.MCPClients, clientID)
}

// authRequest is an authorization request after its checks.
type authRequest struct {
	ClientID, ClientName, RedirectURI, State, Challenge string
}

// values are the parameters the consent form sends back.
func (q authRequest) values() url.Values {
	return url.Values{
		"client_id":             {q.ClientID},
		"redirect_uri":          {q.RedirectURI},
		"state":                 {q.State},
		"code_challenge":        {q.Challenge},
		"code_challenge_method": {"S256"},
		"response_type":         {"code"},
	}
}

// fingerprint ties a consent token to exactly these parameters.
func (q authRequest) fingerprint() string {
	sum := sha256.Sum256([]byte(q.values().Encode()))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// checkAuthRequest checks an authorization request. Until the client and its redirect address
// are known to be good, a failure must never redirect, so every failure here is a page.
func (m *mcpAuth) checkAuthRequest(r *http.Request, q url.Values) (authRequest, string) {
	clientID := q.Get("client_id")
	if !m.clientAllowed(clientID) {
		return authRequest{}, "This program is not allowed to sign in to this documentation."
	}
	doc, err := m.clients.get(r, clientID)
	if err != nil {
		m.a.s.log.Warn("mcp authorize", "client", clientID, "result", "rejected", "reason", err.Error())
		return authRequest{}, "The program's description could not be loaded."
	}
	redirect := q.Get("redirect_uri")
	if !doc.allowsRedirect(redirect) {
		return authRequest{}, "The program asked to return to an address it has not registered."
	}
	switch {
	case q.Get("response_type") != "code":
		return authRequest{}, "The request asks for an unsupported response type."
	case q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256":
		return authRequest{}, "The request lacks a PKCE challenge with S256."
	case q.Get("resource") != "" && q.Get("resource") != m.resource:
		return authRequest{}, "The request is for another server."
	}
	return authRequest{
		ClientID:    clientID,
		ClientName:  doc.name(),
		RedirectURI: redirect,
		State:       q.Get("state"),
		Challenge:   q.Get("code_challenge"),
	}, ""
}

// authorize shows the consent page to a signed-in, allowed account; everyone else logs in
// first and comes back here. An account that is not allowed ends on the login's refusal page.
func (m *mcpAuth) authorize(w http.ResponseWriter, r *http.Request) {
	req, problem := m.checkAuthRequest(r, r.URL.Query())
	if problem != "" {
		m.refuse(w, problem)
		return
	}
	sess, ok := m.a.session(r)
	if !ok {
		http.Redirect(w, r, loginPath(r.URL.RequestURI()), http.StatusFound)
		return
	}
	token, err := m.a.signer.seal(mcpConsentPurpose, consentToken{
		ID: sess.ID, Request: req.fingerprint(), Expires: m.a.now().Add(mcpConsentTTL).Unix(),
	})
	if err != nil {
		m.a.s.log.Error("seal consent", "error", err.Error())
		http.Error(w, "sign-in failed", http.StatusInternalServerError)
		return
	}
	host := m.issuer
	if u, err := url.Parse(m.issuer); err == nil {
		host = u.Host
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	_ = consentTemplate.Execute(w, struct { // the status is sent; a failed write has no one left to tell
		Logo                                template.HTML
		Client, Host, Account, RedirectHost string
		Fields                              url.Values
		Token                               string
	}{
		Logo:         template.HTML(logoSVG), // embedded at build time, not user input
		Client:       req.ClientName,
		Host:         host,
		Account:      sess.Login,
		RedirectHost: redirectHost(req.RedirectURI),
		Fields:       req.values(),
		Token:        token,
	})
}

// consentToken binds the consent form to the account and the request it was shown for.
type consentToken struct {
	ID      int64  `json:"id"`
	Request string `json:"req"`
	Expires int64  `json:"exp"`
}

// consent takes the answer of the consent page.
func (m *mcpAuth) consent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	req, problem := m.checkAuthRequest(r, r.PostForm)
	if problem != "" {
		m.refuse(w, problem)
		return
	}
	sess, ok := m.a.session(r)
	var ct consentToken
	if !ok || m.a.signer.open(mcpConsentPurpose, r.PostForm.Get("consent"), &ct) != nil ||
		ct.ID != sess.ID || ct.Request != req.fingerprint() || expired(ct.Expires, m.a.now()) {
		m.a.s.log.Warn("mcp authorize", "client", req.ClientID, "result", "rejected", "reason", "consent not verified")
		renderPage(w, http.StatusForbidden, page{Title: "Sign-in not confirmed",
			Text: "The confirmation could not be verified. Start the sign-in again from your program.", Link: "/", LinkText: "Go to the docs"})
		return
	}

	back, _ := url.Parse(req.RedirectURI) // checked against the client's description above
	q := back.Query()
	if req.State != "" {
		q.Set("state", req.State)
	}
	q.Set("iss", m.issuer)
	if r.PostForm.Get("decision") != "allow" {
		m.a.s.log.Info("mcp authorize", "client", req.ClientID, "github_id", sess.ID, "result", "denied")
		q.Set("error", "access_denied")
		back.RawQuery = q.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
		return
	}
	code := randomToken()
	m.mu.Lock()
	m.dropExpired()
	m.codes[code] = issuedCode{ID: sess.ID, Client: req.ClientID, RedirectURI: req.RedirectURI,
		Challenge: req.Challenge, Expires: m.a.now().Add(mcpCodeTTL)}
	m.mu.Unlock()
	m.a.s.log.Info("mcp authorize", "client", req.ClientID, "github_id", sess.ID, "result", "allowed")
	q.Set("code", code)
	back.RawQuery = q.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (m *mcpAuth) refuse(w http.ResponseWriter, problem string) {
	renderPage(w, http.StatusBadRequest, page{Title: "Sign-in refused", Text: problem, Link: "/", LinkText: "Go to the docs"})
}

// dropExpired forgets codes and spent serials that can no longer be used. Callers hold m.mu.
func (m *mcpAuth) dropExpired() {
	now := m.a.now()
	for code, c := range m.codes {
		if !now.Before(c.Expires) {
			delete(m.codes, code)
		}
	}
	for serial, exp := range m.spent {
		if expired(exp, now) {
			delete(m.spent, serial)
		}
	}
}

// issueTokens trades a code or a refresh token for new tokens.
func (m *mcpAuth) issueTokens(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, "invalid_request", "invalid form")
		return
	}
	f := r.PostForm
	if f.Get("resource") != "" && f.Get("resource") != m.resource {
		oauthError(w, "invalid_target", "the token is for another server")
		return
	}
	var (
		id        int64
		client    string
		loginEnds int64
		grant     = f.Get("grant_type")
	)
	switch grant {
	case "authorization_code":
		m.mu.Lock()
		c, ok := m.codes[f.Get("code")]
		delete(m.codes, f.Get("code"))
		m.mu.Unlock()
		verifier := sha256.Sum256([]byte(f.Get("code_verifier")))
		if !ok || !m.a.now().Before(c.Expires) || c.Client != f.Get("client_id") || c.RedirectURI != f.Get("redirect_uri") ||
			subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(verifier[:])), []byte(c.Challenge)) != 1 {
			m.tokenRefused(w, grant, c.ID)
			return
		}
		id, client, loginEnds = c.ID, c.Client, m.a.now().Add(m.a.s.cfg.SessionTTL).Unix()
	case "refresh_token":
		var t mcpToken
		if m.a.signer.open(mcpRefreshPurpose, f.Get("refresh_token"), &t) != nil || expired(t.Expires, m.a.now()) ||
			t.Resource != m.resource || !m.clientAllowed(t.Client) || (f.Get("client_id") != "" && f.Get("client_id") != t.Client) {
			m.tokenRefused(w, grant, t.ID)
			return
		}
		m.mu.Lock()
		_, used := m.spent[t.Serial]
		if !used {
			m.dropExpired()
			m.spent[t.Serial] = t.Expires
		}
		m.mu.Unlock()
		if used {
			m.tokenRefused(w, grant, t.ID)
			return
		}
		id, client, loginEnds = t.ID, t.Client, t.LoginEnds
	default:
		oauthError(w, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	if !m.a.allowed[id] || expired(loginEnds, m.a.now()) {
		m.tokenRefused(w, grant, id)
		return
	}

	now := m.a.now()
	access, err1 := m.a.signer.seal(mcpAccessPurpose, mcpToken{ID: id, Client: client, Resource: m.resource,
		Expires: min(now.Add(mcpAccessTTL).Unix(), loginEnds)})
	refresh, err2 := m.a.signer.seal(mcpRefreshPurpose, mcpToken{ID: id, Client: client, Resource: m.resource,
		Expires: loginEnds, LoginEnds: loginEnds, Serial: randomToken()})
	if err := errors.Join(err1, err2); err != nil {
		m.a.s.log.Error("seal mcp token", "error", err.Error())
		writeOAuthJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
		return
	}
	m.a.s.log.Info("mcp token", "grant", grant, "github_id", id, "client", client, "result", "issued")
	writeOAuthJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    min(int64(mcpAccessTTL/time.Second), loginEnds-now.Unix()),
		"refresh_token": refresh,
	})
}

func (m *mcpAuth) tokenRefused(w http.ResponseWriter, grant string, id int64) {
	m.a.s.log.Warn("mcp token", "grant", grant, "github_id", id, "result", "refused")
	oauthError(w, "invalid_grant", "the grant is invalid, used or expired")
}

func oauthError(w http.ResponseWriter, code, description string) {
	writeOAuthJSON(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
}

func writeOAuthJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the status is sent; a failed write has no one left to tell
}

func redirectHost(address string) string {
	if u, err := url.Parse(address); err == nil {
		return u.Host
	}
	return address
}

var consentTemplate = template.Must(template.New("consent").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Allow access · docgate</title>
<style>
` + brandStyle + `main { padding: 1.5rem 0; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
main p { margin: .5rem 0; }
.buttons { display: flex; gap: .75rem; justify-content: center; margin-top: 1.5rem; }
button { font: inherit; padding: .5rem 1.25rem; border-radius: .4rem; border: 1px solid var(--brand); cursor: pointer; }
button.allow { background: var(--brand); color: #fff; }
button.deny { background: transparent; color: var(--brand); }
</style>
</head>
<body>
<header>
{{.Logo}}
<h1>docgate</h1>
<p class="tagline">{{.Host}}</p>
</header>
<main>
<p><strong>{{.Client}}</strong> wants to read the documentation of <strong>{{.Host}}</strong>, including the private part, as <strong>{{.Account}}</strong>.</p>
<p>After you allow it, your browser returns to <code>{{.RedirectHost}}</code>, the program on your computer.</p>
<form method="post" action="/_mcp/authorize">
{{range $name, $values := .Fields}}{{range $values}}<input type="hidden" name="{{$name}}" value="{{.}}">
{{end}}{{end}}<input type="hidden" name="consent" value="{{.Token}}">
<div class="buttons">
<button class="allow" type="submit" name="decision" value="allow">Allow</button>
<button class="deny" type="submit" name="decision" value="deny">Cancel</button>
</div>
</form>
</main>
</body>
</html>
`))

// clientDoc is the part of a client ID metadata document docgate uses.
type clientDoc struct {
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

func (d clientDoc) name() string {
	if d.ClientName != "" {
		return d.ClientName
	}
	return d.ClientID
}

// allowsRedirect reports whether the document registers address. A loopback address matches
// with any port, as programs on the user's computer pick a free one (RFC 8252); everything
// else must match exactly.
func (d clientDoc) allowsRedirect(address string) bool {
	got, err := url.Parse(address)
	if err != nil || address == "" || got.Fragment != "" {
		return false
	}
	for _, registered := range d.RedirectURIs {
		if registered == address {
			return true
		}
		want, err := url.Parse(registered)
		if err != nil || want.Scheme != "http" || !isLoopback(want.Hostname()) || want.Port() != "" {
			continue
		}
		if got.Scheme == "http" && got.Hostname() == want.Hostname() && got.Path == want.Path && got.RawQuery == want.RawQuery {
			return true
		}
	}
	return false
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// clientDocs loads the documents of the allowed clients and keeps them for clientDocTTL.
type clientDocs struct {
	client *http.Client
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]cachedDoc
}

type cachedDoc struct {
	doc     clientDoc
	fetched time.Time
}

func newClientDocs(allowed []string, hc *http.Client, now func() time.Time) *clientDocs {
	c := http.Client{}
	if hc != nil {
		c = *hc
	}
	c.Timeout = clientDocTimeout
	// A document is read only from the address in the configuration, never from where a
	// redirect points.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &clientDocs{client: &c, now: now, cache: make(map[string]cachedDoc, len(allowed))}
}

// get returns the document at clientID, which the caller has checked against MCP_CLIENTS.
func (c *clientDocs) get(r *http.Request, clientID string) (clientDoc, error) {
	c.mu.Lock()
	cached, ok := c.cache[clientID]
	c.mu.Unlock()
	if ok && c.now().Sub(cached.fetched) < clientDocTTL {
		return cached.doc, nil
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, clientID, nil)
	if err != nil {
		return clientDoc{}, fmt.Errorf("client document request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return clientDoc{}, fmt.Errorf("load client document: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return clientDoc{}, fmt.Errorf("load client document: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxClientDoc+1))
	if err != nil {
		return clientDoc{}, fmt.Errorf("read client document: %w", err)
	}
	if len(body) > maxClientDoc {
		return clientDoc{}, errors.New("client document too large")
	}
	var doc clientDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return clientDoc{}, fmt.Errorf("decode client document: %w", err)
	}
	if doc.ClientID != clientID {
		return clientDoc{}, errors.New("client document names another client")
	}
	c.mu.Lock()
	c.cache[clientID] = cachedDoc{doc: doc, fetched: c.now()}
	c.mu.Unlock()
	return doc, nil
}

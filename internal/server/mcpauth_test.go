package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/config"
	"github.com/cheorges/docgate/internal/server"
)

const loopbackRedirect = "http://localhost:53682/callback"

// signInHarness is a harness whose MCP_CLIENTS lists one client, described by a document on a
// stand-in HTTPS server, the way Claude Code describes itself.
type signInHarness struct {
	*harness
	ClientID string
	// serveDoc answers requests for the client document; tests replace it to misbehave.
	serveDoc func(w http.ResponseWriter, clientID string)
}

func goodClientDoc(w http.ResponseWriter, clientID string) {
	json.NewEncoder(w).Encode(map[string]any{
		"client_id":     clientID,
		"client_name":   "Test Client",
		"redirect_uris": []string{"http://localhost/callback", "http://127.0.0.1/callback"},
	})
}

func newSignInHarness(t *testing.T, adjust ...func(*config.Config)) *signInHarness {
	t.Helper()
	h := &signInHarness{serveDoc: goodClientDoc}
	docs := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/client":
			h.serveDoc(w, h.ClientID)
		case "/elsewhere":
			// A document that would pass every other check: only refusing the redirect stops it.
			goodClientDoc(w, h.ClientID)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(docs.Close)
	h.ClientID = docs.URL + "/client"
	adjust = append([]func(*config.Config){func(c *config.Config) { c.MCPClients = []string{h.ClientID} }}, adjust...)
	h.harness = newHarnessWithDeps(t, server.BuildInfo{}, docs.Client(), adjust...)
	return h
}

// pkce returns a verifier and its S256 challenge.
func pkce(seed string) (verifier, challenge string) {
	verifier = strings.Repeat(seed, 43/len(seed)+1)[:43]
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func (h *signInHarness) authorizeQuery(challenge string, change ...func(url.Values)) url.Values {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {h.ClientID},
		"redirect_uri":          {loopbackRedirect},
		"state":                 {"state-123"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"resource":              {h.Config.PublicURL + "/_mcp"},
	}
	for _, f := range change {
		f(q)
	}
	return q
}

var hiddenField = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)

// consentForm opens the consent page and returns the fields its form would send.
func (h *signInHarness) consentForm(t *testing.T, q url.Values, sess *http.Cookie) url.Values {
	t.Helper()
	resp := h.getWith(t, "/_mcp/authorize?"+q.Encode(), sess)
	b := body(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("consent page: status %d, body %q", resp.StatusCode, b)
	}
	form := url.Values{}
	for _, m := range hiddenField.FindAllStringSubmatch(b, -1) {
		form.Add(m[1], htmlUnescape(m[2]))
	}
	return form
}

func htmlUnescape(s string) string {
	return strings.NewReplacer("&amp;", "&", "&#43;", "+", "&#34;", `"`, "&#39;", "'", "&lt;", "<", "&gt;", ">").Replace(s)
}

func (h *signInHarness) postForm(t *testing.T, path string, form url.Values, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, h.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// code runs the browser part of the sign-in for account and returns the code.
func (h *signInHarness) code(t *testing.T, a account, challenge string) string {
	t.Helper()
	form := h.consentForm(t, h.authorizeQuery(challenge), h.sessionFor(t, a))
	form.Set("decision", "allow")
	resp := h.postForm(t, "/_mcp/authorize", form, h.sessionFor(t, a))
	back, err := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || err != nil {
		t.Fatalf("consent: status %d, Location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if got := back.Scheme + "://" + back.Host + back.Path; got != loopbackRedirect {
		t.Fatalf("redirect to %q, want %q", got, loopbackRedirect)
	}
	if back.Query().Get("state") != "state-123" || back.Query().Get("iss") != h.Config.PublicURL {
		t.Fatalf("redirect query = %v, want state and iss", back.Query())
	}
	return back.Query().Get("code")
}

type tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

func (h *signInHarness) tokenRequest(t *testing.T, form url.Values) (int, tokens) {
	t.Helper()
	resp := h.postForm(t, "/_mcp/token", form)
	var tk tokens
	if err := json.NewDecoder(resp.Body).Decode(&tk); err != nil {
		t.Fatalf("decode token answer: %v", err)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("token answer Cache-Control = %q, want no-store", cc)
	}
	return resp.StatusCode, tk
}

func (h *signInHarness) trade(t *testing.T, code, verifier string) (int, tokens) {
	t.Helper()
	return h.tokenRequest(t, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"client_id": {h.ClientID}, "redirect_uri": {loopbackRedirect}, "resource": {h.Config.PublicURL + "/_mcp"},
	})
}

// signIn runs the whole sign-in for account and returns the tokens.
func (h *signInHarness) signIn(t *testing.T, a account) tokens {
	t.Helper()
	verifier, challenge := pkce("v")
	status, tk := h.trade(t, h.code(t, a, challenge), verifier)
	if status != http.StatusOK || tk.AccessToken == "" || tk.RefreshToken == "" || tk.TokenType != "Bearer" {
		t.Fatalf("token: status %d, %+v", status, tk)
	}
	return tk
}

// mcpWith posts one MCP request with an access token.
func (h *harness) mcpWith(t *testing.T, token, method string, params any) *http.Response {
	t.Helper()
	p, _ := json.Marshal(params)
	req, _ := http.NewRequest(http.MethodPost, h.URL+"/_mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+string(p)+`}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (h *harness) privatePageWith(t *testing.T, token string) (int, string) {
	t.Helper()
	resp := h.mcpWith(t, token, "tools/call", map[string]any{"name": "read_page", "arguments": map[string]any{"path": "private/clinic/escalation"}})
	return resp.StatusCode, body(t, resp)
}

func TestMCPMetadataLeadsToTheSignIn(t *testing.T) {
	h := newSignInHarness(t)

	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/_mcp"} {
		var m map[string]any
		json.NewDecoder(h.get(t, path).Body).Decode(&m)
		if m["resource"] != "https://docs.example.org/_mcp" || m["authorization_servers"].([]any)[0] != "https://docs.example.org" {
			t.Errorf("%s = %v", path, m)
		}
	}

	var m map[string]any
	json.NewDecoder(h.get(t, "/.well-known/oauth-authorization-server").Body).Decode(&m)
	want := map[string]any{
		"issuer":                                "https://docs.example.org",
		"authorization_endpoint":                "https://docs.example.org/_mcp/authorize",
		"token_endpoint":                        "https://docs.example.org/_mcp/token",
		"client_id_metadata_document_supported": true,
		"authorization_response_iss_parameter_supported": true,
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}
	if _, ok := m["registration_endpoint"]; ok {
		t.Error("metadata offers client registration")
	}
}

func TestMCPSignInOpensThePrivateArea(t *testing.T) {
	h := newSignInHarness(t)
	h.upload(t, "main", docsBuild)

	tk := h.signIn(t, alice)
	if tk.ExpiresIn != 3600 {
		t.Errorf("expires_in = %d, want 3600", tk.ExpiresIn)
	}

	status, b := h.privatePageWith(t, tk.AccessToken)
	if status != http.StatusOK || !strings.Contains(b, "NEWS2 score of 7") {
		t.Fatalf("private page with token: %d %q", status, b)
	}

	resp := h.mcpWith(t, tk.AccessToken, "tools/list", map[string]any{})
	if b := body(t, resp); !strings.Contains(b, `"list_branches"`) {
		t.Errorf("tools/list with token = %s, want list_branches", b)
	}
	resp = h.mcpWith(t, tk.AccessToken, "tools/call", map[string]any{"name": "list_branches"})
	if b := body(t, resp); !strings.Contains(b, "main, uploaded 2026-12-13") {
		t.Errorf("list_branches = %s", b)
	}
	resp = h.mcpWith(t, tk.AccessToken, "tools/call", map[string]any{"name": "search_docs", "arguments": map[string]any{"query": "pnpm", "area": "all"}})
	if b := body(t, resp); !strings.Contains(b, "public/guide/setup") || !strings.Contains(b, "private/clinic/escalation-notes") {
		t.Errorf("search_docs area all with token = %s", b)
	}

	wantFields(t, h.one(t, "mcp tool", "tool", "read_page"), map[string]any{"area": "private", "github_id": float64(alice.ID)})
	wantFields(t, h.one(t, "mcp token", "grant", "authorization_code"), map[string]any{"github_id": float64(alice.ID), "result": "issued"})
}

func TestMCPAuthorizeSendsToTheLoginFirst(t *testing.T) {
	h := newSignInHarness(t)
	_, challenge := pkce("x")
	uri := "/_mcp/authorize?" + h.authorizeQuery(challenge).Encode()

	resp := h.get(t, uri)

	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/_auth/login?next="+url.QueryEscape(uri) {
		t.Fatalf("authorize without session: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// The login returns there with every parameter.
	login := h.loginAs(t, alice, uri)
	if login.Header.Get("Location") != uri {
		t.Fatalf("login returns to %q, want %q", login.Header.Get("Location"), uri)
	}
}

func TestMCPAuthorizeRefusesBadRequestsWithoutRedirecting(t *testing.T) {
	h := newSignInHarness(t)
	sess := h.sessionFor(t, alice)
	_, challenge := pkce("x")

	tests := map[string]func(url.Values){
		"unlisted client":         func(q url.Values) { q.Set("client_id", "https://evil.example/client") },
		"foreign redirect":        func(q url.Values) { q.Set("redirect_uri", "https://evil.example/callback") },
		"loopback, other path":    func(q url.Values) { q.Set("redirect_uri", "http://localhost:53682/steal") },
		"loopback over https":     func(q url.Values) { q.Set("redirect_uri", "https://localhost:53682/callback") },
		"redirect with fragment":  func(q url.Values) { q.Set("redirect_uri", loopbackRedirect+"#x") },
		"no PKCE":                 func(q url.Values) { q.Del("code_challenge") },
		"plain PKCE":              func(q url.Values) { q.Set("code_challenge_method", "plain") },
		"token response type":     func(q url.Values) { q.Set("response_type", "token") },
		"resource of another API": func(q url.Values) { q.Set("resource", "https://other.example/_mcp") },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			resp := h.getWith(t, "/_mcp/authorize?"+h.authorizeQuery(challenge, change).Encode(), sess)
			if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
				t.Fatalf("status %d, Location %q; want 400 without redirect", resp.StatusCode, resp.Header.Get("Location"))
			}
		})
	}
}

func TestMCPAuthorizeAcceptsLoopbackOnAnyPort(t *testing.T) {
	h := newSignInHarness(t)
	sess := h.sessionFor(t, alice)
	_, challenge := pkce("x")
	for _, redirect := range []string{"http://localhost:1/callback", "http://127.0.0.1:65000/callback", "http://localhost/callback"} {
		h.consentForm(t, h.authorizeQuery(challenge, func(q url.Values) { q.Set("redirect_uri", redirect) }), sess)
	}
}

func TestMCPConsentPageNamesClientAndAccount(t *testing.T) {
	h := newSignInHarness(t)
	_, challenge := pkce("x")
	resp := h.getWith(t, "/_mcp/authorize?"+h.authorizeQuery(challenge).Encode(), h.sessionFor(t, alice))
	b := body(t, resp)
	wantIn(t, b, "Test Client", "docs.example.org", "alice", "localhost:53682", `value="allow"`, "<svg")
	if resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("Cache-Control") != "private, no-store" {
		t.Errorf("headers: X-Frame-Options %q, Cache-Control %q", resp.Header.Get("X-Frame-Options"), resp.Header.Get("Cache-Control"))
	}
}

func TestMCPConsentNeedsItsOwnToken(t *testing.T) {
	h := newSignInHarness(t)
	sess := h.sessionFor(t, alice)
	_, challenge := pkce("x")
	form := h.consentForm(t, h.authorizeQuery(challenge), sess)
	form.Set("decision", "allow")

	forged := url.Values{}
	for k, v := range form {
		forged[k] = v
	}
	forged.Del("consent")
	if resp := h.postForm(t, "/_mcp/authorize", forged, sess); resp.StatusCode != http.StatusForbidden {
		t.Errorf("without consent token: status %d, want 403", resp.StatusCode)
	}

	otherState := url.Values{}
	for k, v := range form {
		otherState[k] = v
	}
	otherState.Set("state", "another")
	if resp := h.postForm(t, "/_mcp/authorize", otherState, sess); resp.StatusCode != http.StatusForbidden {
		t.Errorf("token of another request: status %d, want 403", resp.StatusCode)
	}

	if resp := h.postForm(t, "/_mcp/authorize", form, h.sessionFor(t, bob)); resp.StatusCode != http.StatusForbidden {
		t.Errorf("token of another account: status %d, want 403", resp.StatusCode)
	}

	h.Clock.Advance(11 * time.Minute)
	if resp := h.postForm(t, "/_mcp/authorize", form, h.sessionFor(t, alice)); resp.StatusCode != http.StatusForbidden {
		t.Errorf("expired consent token: status %d, want 403", resp.StatusCode)
	}
}

func TestMCPConsentCancelled(t *testing.T) {
	h := newSignInHarness(t)
	sess := h.sessionFor(t, alice)
	_, challenge := pkce("x")
	form := h.consentForm(t, h.authorizeQuery(challenge), sess)
	form.Set("decision", "deny")

	resp := h.postForm(t, "/_mcp/authorize", form, sess)

	back, _ := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || back.Query().Get("error") != "access_denied" || back.Query().Get("code") != "" {
		t.Fatalf("cancel: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestMCPCodeIsUsableOnceWithItsVerifier(t *testing.T) {
	h := newSignInHarness(t)
	verifier, challenge := pkce("v")

	code := h.code(t, alice, challenge)
	if status, tk := h.trade(t, code, "wrong-verifier-wrong-verifier-wrong-verif"); status != http.StatusBadRequest || tk.Error != "invalid_grant" {
		t.Errorf("wrong verifier: %d %+v", status, tk)
	}
	// A refused attempt uses the code up, so it cannot be guessed at.
	if status, _ := h.trade(t, code, verifier); status != http.StatusBadRequest {
		t.Errorf("code after a refused attempt: status %d, want 400", status)
	}

	code = h.code(t, alice, challenge)
	if status, _ := h.trade(t, code, verifier); status != http.StatusOK {
		t.Fatalf("first trade: status %d", status)
	}
	if status, tk := h.trade(t, code, verifier); status != http.StatusBadRequest || tk.Error != "invalid_grant" {
		t.Errorf("second trade: %d %+v", status, tk)
	}

	code = h.code(t, alice, challenge)
	status, _ := h.tokenRequest(t, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"client_id": {h.ClientID}, "redirect_uri": {"http://localhost:1/callback"}})
	if status != http.StatusBadRequest {
		t.Errorf("other redirect_uri: status %d, want 400", status)
	}

	code = h.code(t, alice, challenge)
	h.Clock.Advance(61 * time.Second)
	if status, _ := h.trade(t, code, verifier); status != http.StatusBadRequest {
		t.Errorf("code after 61 s: status %d, want 400", status)
	}
}

func TestMCPRefreshReplacesTheTokenAndKeepsTheEnd(t *testing.T) {
	h := newSignInHarness(t)
	h.upload(t, "main", docsBuild)
	tk := h.signIn(t, alice)
	refresh := func(token string) (int, tokens) {
		return h.tokenRequest(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {h.ClientID}})
	}

	h.Clock.Advance(61 * time.Minute)
	if status, _ := h.privatePageWith(t, tk.AccessToken); status != http.StatusUnauthorized {
		t.Errorf("expired access token: status %d, want 401", status)
	}
	if status, b := h.privatePageWith(t, tk.AccessToken); status == http.StatusOK || strings.Contains(b, "NEWS2") {
		t.Errorf("expired access token read private text")
	}

	status, next := refresh(tk.RefreshToken)
	if status != http.StatusOK || next.AccessToken == "" || next.RefreshToken == tk.RefreshToken {
		t.Fatalf("refresh: %d %+v", status, next)
	}
	if status, _ := h.privatePageWith(t, next.AccessToken); status != http.StatusOK {
		t.Errorf("new access token: status %d", status)
	}
	if status, tk := refresh(tk.RefreshToken); status != http.StatusBadRequest || tk.Error != "invalid_grant" {
		t.Errorf("used refresh token again: %d %+v", status, tk)
	}
	if status, _ := refresh(next.AccessToken); status != http.StatusBadRequest {
		t.Errorf("access token as refresh token: status %d, want 400", status)
	}
	if status, _ := h.privatePageWith(t, next.RefreshToken); status != http.StatusUnauthorized {
		t.Errorf("refresh token as access token: status %d, want 401", status)
	}

	// Refreshing never extends the sign-in beyond SESSION_TTL after the login.
	h.Clock.Advance(h.Config.SessionTTL)
	if status, _ := refresh(next.RefreshToken); status != http.StatusBadRequest {
		t.Errorf("refresh after SESSION_TTL: status %d, want 400", status)
	}
}

func TestMCPTokenOfARemovedAccountOpensNothing(t *testing.T) {
	before := newSignInHarness(t)
	tk := before.signIn(t, alice)

	after := newSignInHarness(t, func(c *config.Config) { c.AllowedUsers = []config.User{{ID: bob.ID}} })
	after.upload(t, "main", docsBuild)

	if status, _ := after.privatePageWith(t, tk.AccessToken); status != http.StatusUnauthorized {
		t.Errorf("private page: status %d, want 401", status)
	}
	status, refreshed := after.tokenRequest(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tk.RefreshToken}})
	if status != http.StatusBadRequest || refreshed.Error != "invalid_grant" {
		t.Errorf("refresh: %d %+v", status, refreshed)
	}
	text, isError := after.toolText(t, "read_page", map[string]any{"path": "public/guide/setup"})
	if isError || !strings.Contains(text, "Install Node 22") {
		t.Errorf("public page with a token of a removed account = %q", text)
	}
}

func TestMCPTokenOfAnotherInstanceOpensNothing(t *testing.T) {
	tk := newSignInHarness(t).signIn(t, alice)

	other := newSignInHarness(t, func(c *config.Config) { c.PublicURL = "https://other.example.org" })
	other.upload(t, "main", docsBuild)

	if status, _ := other.privatePageWith(t, tk.AccessToken); status != http.StatusUnauthorized {
		t.Errorf("token of another instance: status %d, want 401", status)
	}
}

func TestMCPSignInLogsNoSecrets(t *testing.T) {
	h := newSignInHarness(t)
	h.upload(t, "main", docsBuild)
	verifier, challenge := pkce("s")
	sess := h.sessionFor(t, alice)
	form := h.consentForm(t, h.authorizeQuery(challenge), sess)
	form.Set("decision", "allow")
	back, _ := url.Parse(h.postForm(t, "/_mcp/authorize", form, sess).Header.Get("Location"))
	code := back.Query().Get("code")
	_, tk := h.trade(t, code, verifier)
	_, next := h.tokenRequest(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tk.RefreshToken}})
	h.mcpWith(t, next.AccessToken, "tools/call", map[string]any{"name": "search_docs", "arguments": map[string]any{"query": "secretquery", "area": "all"}})

	logs := h.Log.String()
	for name, secret := range map[string]string{
		"code": code, "code_verifier": verifier, "code_challenge": challenge, "consent token": form.Get("consent"),
		"access token": tk.AccessToken, "refresh token": tk.RefreshToken, "second access token": next.AccessToken,
		"search text": "secretquery",
	} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log contains the %s", name)
		}
	}
	wantFields(t, h.one(t, "mcp authorize", "result", "allowed"), map[string]any{"github_id": float64(alice.ID), "client": h.ClientID})
	wantFields(t, h.one(t, "mcp token", "grant", "refresh_token"), map[string]any{"result": "issued"})
}

func TestMCPAuthorizeRefusesClientDocumentsThatDoNotHold(t *testing.T) {
	tests := map[string]func(w http.ResponseWriter, clientID string){
		"another client_id": func(w http.ResponseWriter, _ string) {
			json.NewEncoder(w).Encode(map[string]any{"client_id": "https://evil.example/client", "redirect_uris": []string{"http://localhost/callback"}})
		},
		"redirect to another document": func(w http.ResponseWriter, _ string) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(http.StatusFound)
		},
		"server error": func(w http.ResponseWriter, _ string) { http.Error(w, "down", http.StatusInternalServerError) },
		"too large": func(w http.ResponseWriter, clientID string) {
			w.Write([]byte(`{"client_id":"` + clientID + `","redirect_uris":["http://localhost/callback"],"pad":"` + strings.Repeat("x", 70<<10) + `"}`))
		},
		"not JSON": func(w http.ResponseWriter, _ string) { w.Write([]byte("<html>")) },
	}
	for name, serve := range tests {
		t.Run(name, func(t *testing.T) {
			h := newSignInHarness(t)
			h.serveDoc = serve
			_, challenge := pkce("x")
			resp := h.getWith(t, "/_mcp/authorize?"+h.authorizeQuery(challenge).Encode(), h.sessionFor(t, alice))
			if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
				t.Fatalf("status %d, Location %q; want 400 without redirect", resp.StatusCode, resp.Header.Get("Location"))
			}
		})
	}
}

func TestMCPConsentNeverRedirectsToAForeignAddress(t *testing.T) {
	h := newSignInHarness(t)
	sess := h.sessionFor(t, alice)
	_, challenge := pkce("x")
	form := h.consentForm(t, h.authorizeQuery(challenge), sess)
	for _, redirect := range []string{"https://evil.example/callback", "http://localhost:53682/steal"} {
		for _, decision := range []string{"allow", "deny"} {
			forged := url.Values{}
			for k, v := range form {
				forged[k] = v
			}
			forged.Set("redirect_uri", redirect)
			forged.Set("decision", decision)
			resp := h.postForm(t, "/_mcp/authorize", forged, sess)
			if resp.StatusCode == http.StatusFound || resp.Header.Get("Location") != "" {
				t.Errorf("%s with %s: status %d, Location %q; want no redirect", decision, redirect, resp.StatusCode, resp.Header.Get("Location"))
			}
		}
	}
}

func TestMCPExpiredTokenAsksToRenew(t *testing.T) {
	h := newSignInHarness(t)
	h.upload(t, "main", docsBuild)
	tk := h.signIn(t, alice)
	h.Clock.Advance(61 * time.Minute)

	for _, call := range []map[string]any{
		{"name": "list_branches"},
		{"name": "search_docs", "arguments": map[string]any{"query": "pnpm", "area": "all"}},
		{"name": "read_page", "arguments": map[string]any{"path": "private/clinic/escalation"}},
	} {
		resp := h.mcpWith(t, tk.AccessToken, "tools/call", call)
		if b := body(t, resp); resp.StatusCode != http.StatusUnauthorized || strings.Contains(b, "NEWS2") {
			t.Errorf("%v with an expired token: status %d, body %q; want 401", call, resp.StatusCode, b)
		}
		if got := resp.Header.Get("WWW-Authenticate"); !strings.Contains(got, `error="invalid_token"`) {
			t.Errorf("%v: WWW-Authenticate = %q, want invalid_token", call, got)
		}
	}
	// Reading the public part needs no token, so a stale one does not get in the way.
	resp := h.mcpWith(t, tk.AccessToken, "tools/call", map[string]any{"name": "read_page", "arguments": map[string]any{"path": "public/guide/setup"}})
	if b := body(t, resp); resp.StatusCode != http.StatusOK || !strings.Contains(b, "Install Node 22") {
		t.Errorf("public page with an expired token: %d %q", resp.StatusCode, b)
	}
	// Without any token, list_branches does not exist.
	m := h.mcpCall(t, "tools/call", map[string]any{"name": "list_branches"})
	if _, ok := m["error"]; !ok {
		t.Errorf("list_branches without a token = %v, want an unknown-tool error", m)
	}
}

func TestMCPClientRemovedFromTheSettingLosesAccess(t *testing.T) {
	h := newSignInHarness(t)
	tk := h.signIn(t, alice)

	// The same instance restarted without the client: same secret, address and accounts.
	after := newHarnessWithDeps(t, server.BuildInfo{}, nil, func(c *config.Config) { c.MCPClients = []string{"https://other.example/client"} })
	after.upload(t, "main", docsBuild)
	if status, _ := after.privatePageWith(t, tk.AccessToken); status != http.StatusUnauthorized {
		t.Errorf("access token of a removed client: status %d, want 401", status)
	}
	afterSignIn := &signInHarness{harness: after}
	if status, tk := afterSignIn.tokenRequest(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tk.RefreshToken}}); status != http.StatusBadRequest || tk.Error != "invalid_grant" {
		t.Errorf("refresh by a removed client: %d %+v", status, tk)
	}
}

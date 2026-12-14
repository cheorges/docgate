package server_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/config"
)

var (
	alice = account{ID: 1001, Login: "alice"}
	bob   = account{ID: 1002, Login: "bob"}
)

var privateBuild = map[string]string{
	"public/index.html":        "home",
	"private/index.html":       "secret home",
	"private/guide.html":       "secret guide",
	"private/assets/app.js":    "secret script",
	"private/setup/index.html": "secret setup",
}

// getWith sends GET path with the given cookies attached by hand: the session cookie is
// Secure, and a cookie jar would not send it to the plain-HTTP test server.
func (h *harness) getWith(t *testing.T, path string, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for _, c := range cookies {
		req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// loginStart opens /_auth/login and returns the login cookie and the address at GitHub the
// browser is sent to.
func (h *harness) loginStart(t *testing.T, next string) (*http.Cookie, *url.URL) {
	t.Helper()
	resp := h.get(t, "/_auth/login?next="+url.QueryEscape(next))
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("login: status = %d, want 302", resp.StatusCode)
	}
	c := cookieNamed(resp, "docgate_login")
	if c == nil {
		t.Fatal("login: no login cookie set")
	}
	to, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("login: Location: %v", err)
	}
	return c, to
}

// atGitHub follows the browser to GitHub's authorize page and returns where GitHub sends it
// back to, as a path with query on docgate.
func (h *harness) atGitHub(t *testing.T, authorize *url.URL) string {
	t.Helper()
	resp, err := h.Client.Get(authorize.String())
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: status = %d, want 302 (%s)", resp.StatusCode, body(t, resp))
	}
	back, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("authorize: Location: %v", err)
	}
	if want := h.Config.OAuthCallbackURL; back.Scheme+"://"+back.Host+back.Path != want {
		t.Fatalf("GitHub sends the browser to %s, want %s", back, want)
	}
	return back.RequestURI()
}

// loginAs runs the whole login as account a, starting from next, and returns the answer to
// the return from GitHub.
func (h *harness) loginAs(t *testing.T, a account, next string) *http.Response {
	t.Helper()
	h.GitHub.SignIn(a)
	loginC, authorize := h.loginStart(t, next)
	return h.getWith(t, h.atGitHub(t, authorize), loginC)
}

// sessionFor logs a in and returns the session cookie.
func (h *harness) sessionFor(t *testing.T, a account) *http.Cookie {
	t.Helper()
	resp := h.loginAs(t, a, "/")
	c := cookieNamed(resp, "docgate_session")
	if c == nil {
		t.Fatalf("login as %s: status %d, no session cookie", a.Login, resp.StatusCode)
	}
	return c
}

func (h *harness) wantLoginRedirect(t *testing.T, path string, cookies ...*http.Cookie) {
	t.Helper()
	resp := h.getWith(t, path, cookies...)
	want := "/_auth/login?next=" + url.QueryEscape(path)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != want {
		t.Fatalf("GET %s: %d to %q, want 302 to %q", path, resp.StatusCode, resp.Header.Get("Location"), want)
	}
}

func TestLoginReturnsToThePrivatePage(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", privateBuild)

	resp := h.loginAs(t, alice, "/main/private/guide")

	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/main/private/guide" {
		t.Fatalf("callback: %d to %q, want 302 to /main/private/guide", resp.StatusCode, resp.Header.Get("Location"))
	}
	sess := cookieNamed(resp, "docgate_session")
	if sess == nil {
		t.Fatal("no session cookie")
	}
	if !sess.HttpOnly || !sess.Secure || sess.SameSite != http.SameSiteLaxMode || sess.Path != "/" {
		t.Fatalf("session cookie attributes: HttpOnly=%v Secure=%v SameSite=%v Path=%q", sess.HttpOnly, sess.Secure, sess.SameSite, sess.Path)
	}
	if c := cookieNamed(resp, "docgate_login"); c == nil || c.MaxAge >= 0 {
		t.Fatal("callback does not remove the login cookie")
	}

	for path, want := range map[string]string{
		"/main/private/":              "secret home",
		"/main/private/guide":         "secret guide",
		"/main/private/assets/app.js": "secret script",
		"/main/private/setup/":        "secret setup",
	} {
		resp := h.getWith(t, path, sess)
		if got := body(t, resp); resp.StatusCode != http.StatusOK || got != want {
			t.Fatalf("GET %s: %d %q, want 200 %q", path, resp.StatusCode, got, want)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.HasPrefix(cc, "private") {
			t.Fatalf("GET %s: Cache-Control = %q, want it to start with private", path, cc)
		}
	}
	if resp := h.getWith(t, "/main/private", sess); resp.Header.Get("Location") != "/main/private/" {
		t.Fatalf("GET /main/private: Location = %q, want /main/private/", resp.Header.Get("Location"))
	}
	if resp := h.getWith(t, "/unknown/private/", sess); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown slug with session: status = %d, want 404", resp.StatusCode)
	}
}

func TestLoginSendsTheBrowserToGitHubWithPKCE(t *testing.T) {
	h := newHarness(t)

	_, to := h.loginStart(t, "/main/private/")

	q := to.Query()
	if to.Path != "/login/oauth/authorize" || q.Get("client_id") != h.Config.GitHubClientID ||
		q.Get("redirect_uri") != h.Config.OAuthCallbackURL || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) != 43 || q.Get("state") == "" {
		t.Fatalf("authorize address = %s", to)
	}
	if q.Has("scope") {
		t.Fatalf("login asks for scopes %q; the public profile needs none", q.Get("scope"))
	}
	if _, second := h.loginStart(t, "/"); second.Query().Get("state") == q.Get("state") {
		t.Fatal("two logins share one state")
	}
}

func TestOnlyTheAccountNumberDecides(t *testing.T) {
	tests := []struct {
		name    string
		account account
		allowed bool
	}{
		{"allowed number with a new name", account{ID: 1001, Login: "alice-renamed"}, true},
		{"allowed number without a name in the list", bob, true},
		{"allowed name with a foreign number", account{ID: 9999, Login: "alice"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)

			resp := h.loginAs(t, tt.account, "/main/private/")

			sess := cookieNamed(resp, "docgate_session")
			if tt.allowed {
				if resp.StatusCode != http.StatusFound || sess == nil {
					t.Fatalf("status = %d, session = %v; want 302 with a session", resp.StatusCode, sess)
				}
				return
			}
			if resp.StatusCode != http.StatusForbidden || sess != nil {
				t.Fatalf("status = %d, session = %v; want 403 without a session", resp.StatusCode, sess)
			}
			b := body(t, resp)
			for _, want := range []string{tt.account.Login, strconv.FormatInt(tt.account.ID, 10), `href="/_auth/logout"`} {
				if !strings.Contains(b, want) {
					t.Fatalf("403 page lacks %q:\n%s", want, b)
				}
			}
		})
	}
}

func TestRefusedPageEscapesTheGitHubName(t *testing.T) {
	h := newHarness(t)

	resp := h.loginAs(t, account{ID: 9999, Login: "<script>x</script>"}, "/")

	if b := body(t, resp); strings.Contains(b, "<script>") {
		t.Fatalf("403 page writes the name unescaped:\n%s", b)
	}
}

func TestCallbackRejectsAForeignOrStaleState(t *testing.T) {
	tests := []struct {
		name   string
		mangle func(t *testing.T, h *harness, back string, loginC *http.Cookie) (string, []*http.Cookie)
	}{
		{"wrong state", func(_ *testing.T, _ *harness, back string, c *http.Cookie) (string, []*http.Cookie) {
			u, _ := url.Parse(back)
			q := u.Query()
			q.Set("state", "forged")
			u.RawQuery = q.Encode()
			return u.RequestURI(), []*http.Cookie{c}
		}},
		{"no login cookie", func(_ *testing.T, _ *harness, back string, _ *http.Cookie) (string, []*http.Cookie) {
			return back, nil
		}},
		{"tampered login cookie", func(_ *testing.T, _ *harness, back string, c *http.Cookie) (string, []*http.Cookie) {
			return back, []*http.Cookie{{Name: c.Name, Value: "x" + c.Value}}
		}},
		{"login cookie older than ten minutes", func(_ *testing.T, h *harness, back string, c *http.Cookie) (string, []*http.Cookie) {
			h.Clock.Advance(10*time.Minute + time.Second)
			return back, []*http.Cookie{c}
		}},
		{"login cookie of another login", func(t *testing.T, h *harness, back string, _ *http.Cookie) (string, []*http.Cookie) {
			other, _ := h.loginStart(t, "/")
			return back, []*http.Cookie{other}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.GitHub.SignIn(alice)
			loginC, authorize := h.loginStart(t, "/main/private/")
			back := h.atGitHub(t, authorize)

			path, cookies := tt.mangle(t, h, back, loginC)
			resp := h.getWith(t, path, cookies...)

			if resp.StatusCode != http.StatusBadRequest || cookieNamed(resp, "docgate_session") != nil {
				t.Fatalf("status = %d, session = %v; want 400 without a session", resp.StatusCode, cookieNamed(resp, "docgate_session"))
			}
		})
	}
}

func TestCallbackWithoutCodeOrWithARefusedCode(t *testing.T) {
	t.Run("GitHub sends no code", func(t *testing.T) {
		h := newHarness(t)
		loginC, authorize := h.loginStart(t, "/")
		resp := h.getWith(t, "/_auth/callback?error=access_denied&state="+authorize.Query().Get("state"), loginC)
		if resp.StatusCode != http.StatusBadRequest || cookieNamed(resp, "docgate_session") != nil {
			t.Fatalf("status = %d; want 400 without a session", resp.StatusCode)
		}
	})
	t.Run("GitHub refuses the code", func(t *testing.T) {
		h := newHarness(t)
		h.GitHub.SignIn(alice)
		h.GitHub.RefuseCodes()
		loginC, authorize := h.loginStart(t, "/")
		resp := h.getWith(t, h.atGitHub(t, authorize), loginC)
		if resp.StatusCode != http.StatusBadGateway || cookieNamed(resp, "docgate_session") != nil {
			t.Fatalf("status = %d; want 502 without a session", resp.StatusCode)
		}
	})
}

func TestNextStaysOnThisHost(t *testing.T) {
	tests := map[string]string{
		"https://evil.example/x":  "/",
		"//evil.example/x":        "/",
		"/\\evil.example/x":       "/",
		"evil.example":            "/",
		"":                        "/",
		"javascript:alert(1)":     "/",
		"/main/private/guide":     "/main/private/guide",
		"/main/private/a?tab=two": "/main/private/a?tab=two",
	}
	for next, want := range tests {
		t.Run(next, func(t *testing.T) {
			h := newHarness(t)

			resp := h.loginAs(t, alice, next)

			if got := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || got != want {
				t.Fatalf("callback: %d to %q, want 302 to %q", resp.StatusCode, got, want)
			}
		})
	}
}

func TestExpiredSessionLeadsBackToLogin(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.SessionTTL = time.Hour })
	h.upload(t, "main", privateBuild)
	sess := h.sessionFor(t, alice)

	h.Clock.Advance(time.Hour - time.Second)
	if resp := h.getWith(t, "/main/private/", sess); resp.StatusCode != http.StatusOK {
		t.Fatalf("one second before expiry: status = %d, want 200", resp.StatusCode)
	}
	h.Clock.Advance(time.Second)
	h.wantLoginRedirect(t, "/main/private/", sess)
}

func TestRemovedAccountLosesAccessAfterRestart(t *testing.T) {
	before := newHarness(t)
	sess := before.sessionFor(t, alice)

	after := newHarness(t, func(c *config.Config) { c.AllowedUsers = []config.User{{ID: bob.ID}} })
	after.upload(t, "main", privateBuild)

	after.wantLoginRedirect(t, "/main/private/", sess)
}

func TestForgedSessionsAreIgnored(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", privateBuild)
	sess := h.sessionFor(t, alice)

	other := newHarness(t, func(c *config.Config) { c.SessionSecret = []byte("another-secret-of-at-least-32-bytes!") })
	foreign := other.sessionFor(t, alice)

	payload, mac, _ := strings.Cut(sess.Value, ".")
	for name, value := range map[string]string{
		"other secret": foreign.Value,
		"changed mac":  payload + "." + strings.Repeat("A", len(mac)),
		"no mac":       payload,
		"garbage":      "not-a-session",
		"login cookie": "",
	} {
		t.Run(name, func(t *testing.T) {
			if name == "login cookie" {
				// A login cookie's value is signed too, but for another purpose.
				c, _ := h.loginStart(t, "/")
				value = c.Value
			}
			h.wantLoginRedirect(t, "/main/private/", &http.Cookie{Name: "docgate_session", Value: value})
		})
	}
}

func TestLogoutRemovesTheSession(t *testing.T) {
	h := newHarness(t)

	resp := h.get(t, "/_auth/logout")

	c := cookieNamed(resp, "docgate_session")
	if c == nil || c.MaxAge >= 0 || c.Path != "/" {
		t.Fatalf("logout cookie = %+v, want docgate_session removed at Path=/", c)
	}
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		t.Fatalf("logout: %d to %q, want 302 to /", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestRefusedPersonCanPickAnotherGitHubAccount(t *testing.T) {
	h := newHarness(t)

	resp := h.loginAs(t, account{ID: 9999, Login: "mallory"}, "/main/private/guide")

	b := body(t, resp)
	const link = `href="/_auth/login?account=select&amp;next=%2Fmain%2Fprivate%2Fguide"`
	if !strings.Contains(b, link) {
		t.Fatalf("403 page lacks %s:\n%s", link, b)
	}
	switchResp := h.get(t, "/_auth/login?account=select&next=%2Fmain%2Fprivate%2Fguide")
	to, err := url.Parse(switchResp.Header.Get("Location"))
	if err != nil || to.Query().Get("prompt") != "select_account" {
		t.Fatalf("switching account goes to %q, want GitHub's account picker (prompt=select_account)", switchResp.Header.Get("Location"))
	}
	if _, plain := h.loginStart(t, "/"); plain.Query().Has("prompt") {
		t.Fatal("an ordinary login forces GitHub's account picker")
	}
}

func TestLoginKeepsTheQueryOfThePrivatePage(t *testing.T) {
	h := newHarness(t)

	h.wantLoginRedirect(t, "/main/private/guide?tab=two")
}

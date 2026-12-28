package githubmock_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/cheorges/docgate/internal/githubmock"
)

const callback = "http://localhost:8080/_auth/callback"

var accounts = []githubmock.Account{
	{ID: 1001, Login: "demo-reader", Note: "allowed into the private part"},
	{ID: 2002, Login: "demo-visitor", Note: "not on the list"},
}

func newMock(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(githubmock.New("demo-client", "demo-secret", callback, accounts).Handler())
	t.Cleanup(srv.Close)
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return srv, client
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizeQuery(change ...func(url.Values)) url.Values {
	q := url.Values{
		"client_id": {"demo-client"}, "redirect_uri": {callback}, "state": {"s1"},
		"code_challenge": {challenge("the-verifier")}, "code_challenge_method": {"S256"},
	}
	for _, f := range change {
		f(q)
	}
	return q
}

// signIn chooses the account on the mock's page and returns the code it sends back.
func signIn(t *testing.T, srv *httptest.Server, client *http.Client, id string) string {
	t.Helper()
	form := authorizeQuery()
	form.Set("account", id)
	resp, err := client.PostForm(srv.URL+"/login/oauth/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	back, _ := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(back.String(), callback+"?") || back.Query().Get("state") != "s1" {
		t.Fatalf("choose: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	return back.Query().Get("code")
}

func token(t *testing.T, srv *httptest.Server, client *http.Client, form url.Values) map[string]string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]string
	json.NewDecoder(resp.Body).Decode(&m)
	return m
}

func tradeForm(code string) url.Values {
	return url.Values{"client_id": {"demo-client"}, "client_secret": {"demo-secret"}, "code": {code},
		"redirect_uri": {callback}, "code_verifier": {"the-verifier"}}
}

func TestAuthorizePageOffersTheAccounts(t *testing.T) {
	srv, client := newMock(t)
	resp, err := client.Get(srv.URL + "/login/oauth/authorize?" + authorizeQuery().Encode())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{"GitHub mock", "not GitHub", "demo-reader", "demo-visitor", `name="account" value="1001"`, `name="account" value="2002"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestAuthorizeRefusesWhatGitHubRefuses(t *testing.T) {
	srv, client := newMock(t)
	for name, change := range map[string]func(url.Values){
		"other client":   func(q url.Values) { q.Set("client_id", "x") },
		"other callback": func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") },
		"no PKCE":        func(q url.Values) { q.Del("code_challenge") },
		"no state":       func(q url.Values) { q.Del("state") },
	} {
		resp, err := client.Get(srv.URL + "/login/oauth/authorize?" + authorizeQuery(change).Encode())
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, resp.StatusCode)
		}
	}
}

func TestSignInAsTheChosenAccount(t *testing.T) {
	srv, client := newMock(t)
	for _, tt := range []struct {
		id, login string
	}{{"1001", "demo-reader"}, {"2002", "demo-visitor"}} {
		tk := token(t, srv, client, tradeForm(signIn(t, srv, client, tt.id)))
		if tk["access_token"] == "" {
			t.Fatalf("token for %s: %v", tt.login, tk)
		}
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/user", nil)
		req.Header.Set("Authorization", "Bearer "+tk["access_token"])
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var u struct {
			ID        int64
			Login     string
			AvatarURL string `json:"avatar_url"`
		}
		json.NewDecoder(resp.Body).Decode(&u)
		resp.Body.Close()
		if u.Login != tt.login || u.ID == 0 {
			t.Errorf("GET /user = %+v, want %s", u, tt.login)
		}
		if want := fmt.Sprintf("%s/avatars/%d", srv.URL, u.ID); u.AvatarURL != want {
			t.Errorf("avatar_url = %q, want the mock's own picture %q", u.AvatarURL, want)
		}
		pic, err := client.Get(u.AvatarURL)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(pic.Body)
		pic.Body.Close()
		if pic.StatusCode != http.StatusOK || pic.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(string(body), "<svg") {
			t.Errorf("picture of %s: %d %q", tt.login, pic.StatusCode, pic.Header.Get("Content-Type"))
		}
	}
}

func TestTokenRefusesWhatGitHubRefuses(t *testing.T) {
	srv, client := newMock(t)
	for name, change := range map[string]func(url.Values){
		"wrong secret":   func(f url.Values) { f.Set("client_secret", "x") },
		"wrong verifier": func(f url.Values) { f.Set("code_verifier", "x") },
		"other redirect": func(f url.Values) { f.Set("redirect_uri", "http://localhost:1/cb") },
	} {
		form := tradeForm(signIn(t, srv, client, "1001"))
		change(form)
		if tk := token(t, srv, client, form); tk["error"] != "bad_verification_code" {
			t.Errorf("%s: %v, want bad_verification_code", name, tk)
		}
	}
	code := signIn(t, srv, client, "1001")
	token(t, srv, client, tradeForm(code))
	if tk := token(t, srv, client, tradeForm(code)); tk["error"] == "" {
		t.Errorf("code used twice: %v", tk)
	}
}

func TestChooseRefusesAnUnknownAccount(t *testing.T) {
	srv, client := newMock(t)
	form := authorizeQuery()
	form.Set("account", "42")
	resp, err := client.PostForm(srv.URL+"/login/oauth/authorize", form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status %d, want 400", resp.StatusCode)
	}
}

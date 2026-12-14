package server_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// one returns the single log entry with message msg whose field key is want.
func (h *harness) one(t *testing.T, msg, key string, want any) map[string]any {
	t.Helper()
	var found []map[string]any
	for _, e := range h.logEntries(t, msg) {
		if e[key] == want {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d log entries %q with %s=%v, want 1; log:\n%s", len(found), msg, key, want, h.Log)
	}
	return found[0]
}

func wantFields(t *testing.T, e map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if e[k] != v {
			t.Fatalf("log field %s = %v (%T), want %v in %v", k, e[k], e[k], v, e)
		}
	}
}

func TestRequestsAreLoggedWithPathStatusAndDuration(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	h.get(t, "/main/public/guide?tab=two")
	h.get(t, "/main/public/missing")

	e := h.one(t, "request", "path", "/main/public/guide")
	wantFields(t, e, map[string]any{"method": "GET", "status": float64(200), "level": "INFO"})
	if d, ok := e["duration_ms"].(float64); !ok || d < 0 {
		t.Fatalf("duration_ms = %v, want a number", e["duration_ms"])
	}
	wantFields(t, h.one(t, "request", "path", "/main/public/missing"), map[string]any{"status": float64(404)})
	if strings.Contains(h.Log.String(), "tab=two") {
		t.Fatalf("log holds a query string:\n%s", h.Log)
	}
}

func TestHealthchecksAreLoggedOnlyForDebugging(t *testing.T) {
	h := newHarness(t)

	h.get(t, "/_healthz")

	wantFields(t, h.one(t, "request", "path", "/_healthz"), map[string]any{"level": "DEBUG"})
}

func TestUploadsAndDeletesAreLogged(t *testing.T) {
	h := newHarness(t)
	data := archive(t, sampleBuild)

	h.put(t, "main", h.Config.DeployToken, bytes.NewReader(data))
	h.put(t, "main", h.Config.DeployToken, bytes.NewReader(data))
	h.put(t, "main", h.Config.DeployToken, strings.NewReader("not an archive"))
	h.delete(t, "main", h.Config.DeployToken)
	h.delete(t, "gone", h.Config.DeployToken)

	uploads := h.logEntries(t, "upload")
	if len(uploads) != 3 {
		t.Fatalf("%d upload entries, want 3:\n%s", len(uploads), h.Log)
	}
	wantFields(t, uploads[0], map[string]any{"slug": "main", "bytes": float64(len(data)), "result": "created"})
	wantFields(t, uploads[1], map[string]any{"slug": "main", "bytes": float64(len(data)), "result": "replaced"})
	wantFields(t, uploads[2], map[string]any{"slug": "main", "result": "rejected"})
	if uploads[2]["reason"] == nil {
		t.Fatalf("rejected upload without reason: %v", uploads[2])
	}

	deletes := h.logEntries(t, "delete")
	if len(deletes) != 2 {
		t.Fatalf("%d delete entries, want 2:\n%s", len(deletes), h.Log)
	}
	wantFields(t, deletes[0], map[string]any{"slug": "main", "result": "deleted"})
	wantFields(t, deletes[1], map[string]any{"slug": "gone", "result": "not found"})
}

func TestLoginsAreLoggedWithAccountAndResult(t *testing.T) {
	h := newHarness(t)

	h.loginAs(t, account{ID: 1001, Login: "alice-renamed"}, "/")
	h.loginAs(t, account{ID: 9999, Login: "mallory"}, "/")

	wantFields(t, h.one(t, "login", "github_id", float64(1001)), map[string]any{"github_login": "alice-renamed", "result": "allowed"})
	wantFields(t, h.one(t, "login", "github_id", float64(9999)), map[string]any{"github_login": "mallory", "result": "refused"})
}

func TestLogsHoldNoSecrets(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", privateBuild)
	h.put(t, "main", "Bearer-guess-"+strings.Repeat("x", 30), strings.NewReader("x"))
	h.upload(t, "main", map[string]string{"secret-plan/x": "x"})

	h.GitHub.SignIn(alice)
	loginC, authorize := h.loginStart(t, "/main/private/")
	back := h.atGitHub(t, authorize)
	callback := h.getWith(t, back, loginC)
	sess := cookieNamed(callback, "docgate_session")
	h.getWith(t, "/main/private/guide", sess)
	h.getWith(t, "/_auth/logout", sess)

	// A second login that GitHub refuses runs the branch that logs GitHub's error.
	h.GitHub.RefuseCodes()
	refusedC, refusedAt := h.loginStart(t, "/")
	refusedBack := h.atGitHub(t, refusedAt)
	h.getWith(t, refusedBack, refusedC)

	secrets := map[string]string{
		"deploy token":         h.Config.DeployToken,
		"guessed token":        "Bearer-guess-",
		"login cookie":         loginC.Value,
		"refused login cookie": refusedC.Value,
		"session cookie":       sess.Value,
		"client secret":        h.Config.GitHubClientSecret,
		"session secret":       string(h.Config.SessionSecret),
		"private file name":    "secret-plan",
	}
	for i, back := range []string{back, refusedBack} {
		u, err := url.Parse(back)
		if err != nil {
			t.Fatalf("callback address %q: %v", back, err)
		}
		secrets[fmt.Sprintf("OAuth code %d", i)] = u.Query().Get("code")
		secrets[fmt.Sprintf("state %d", i)] = u.Query().Get("state")
	}
	tokens, verifiers := h.GitHub.Tokens(), h.GitHub.Verifiers()
	if len(tokens) != 1 || len(verifiers) != 2 {
		t.Fatalf("GitHub handed out %d tokens and saw %d verifiers, want 1 and 2", len(tokens), len(verifiers))
	}
	secrets["access token"] = tokens[0]
	for i, v := range verifiers {
		secrets[fmt.Sprintf("PKCE verifier %d", i)] = v
	}

	log := h.Log.String()
	if !strings.Contains(log, `"result":"failed"`) || !strings.Contains(log, `"result":"rejected"`) {
		t.Fatalf("the failed login or the rejected upload is not logged, the test proves nothing:\n%s", log)
	}
	for name, secret := range secrets {
		if secret == "" {
			t.Fatalf("%s is empty, the test proves nothing", name)
		}
		if strings.Contains(log, secret) {
			t.Fatalf("log holds the %s:\n%s", name, log)
		}
	}
}

func (h *harness) delete(t *testing.T, slug, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, h.URL+"/_api/v1/sites/"+slug, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("DELETE %s: %v", slug, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

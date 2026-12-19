package mcp_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cheorges/docgate/internal/mcp"
)

func newServer(t *testing.T, challenge func(http.ResponseWriter, *http.Request)) *httptest.Server {
	t.Helper()
	h := &mcp.Handler{
		Name:         "docgate",
		Version:      "1.2.3",
		Origin:       "https://docs.example.org",
		Instructions: func(*http.Request) string { return "Docs of example" },
		Tools: func(*http.Request) []mcp.Tool {
			return []mcp.Tool{
				{
					Name:        "echo",
					Description: "Echoes its text.",
					InputSchema: map[string]any{"type": "object"},
					Call: func(_ *http.Request, args json.RawMessage) (string, error) {
						var a struct{ Text string }
						if err := json.Unmarshal(args, &a); err != nil {
							return "", err
						}
						if a.Text == "fail" {
							return "", errors.New("it failed")
						}
						if a.Text == "private" {
							return "", mcp.ErrSignInRequired
						}
						return a.Text, nil
					},
				},
			}
		},
		Challenge: challenge,
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url, body string, header ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// rpc posts one JSON-RPC request and decodes the answer.
func rpc(t *testing.T, url, body string) map[string]any {
	t.Helper()
	resp := post(t, url, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestInitializeAnswersWithTheClientsVersionIfSupported(t *testing.T) {
	srv := newServer(t, nil)
	for requested, want := range map[string]string{
		"2025-11-25": "2025-11-25",
		"2025-06-18": "2025-06-18",
		"2024-11-05": "2025-11-25",
	} {
		m := rpc(t, srv.URL, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"`+requested+`"}}`)
		result := m["result"].(map[string]any)
		if result["protocolVersion"] != want {
			t.Errorf("requested %s: protocolVersion = %v, want %s", requested, result["protocolVersion"], want)
		}
		if result["instructions"] != "Docs of example" {
			t.Errorf("instructions = %v", result["instructions"])
		}
		if _, ok := result["capabilities"].(map[string]any)["tools"]; !ok {
			t.Errorf("capabilities = %v, want tools", result["capabilities"])
		}
	}
}

func TestIDComesBackUnchanged(t *testing.T) {
	srv := newServer(t, nil)
	for _, id := range []string{`7`, `"server-discover-probe-1"`} {
		m := rpc(t, srv.URL, `{"jsonrpc":"2.0","id":`+id+`,"method":"ping"}`)
		got, _ := json.Marshal(m["id"])
		if string(got) != id {
			t.Errorf("id = %s, want %s", got, id)
		}
	}
}

func TestServerDiscoverIsAnUnknownMethod(t *testing.T) {
	m := rpc(t, newServer(t, nil).URL, `{"jsonrpc":"2.0","id":"server-discover-probe-1","method":"server/discover","params":{}}`)
	e, ok := m["error"].(map[string]any)
	if !ok || e["code"] != float64(-32601) {
		t.Fatalf("answer = %v, want error -32601", m)
	}
}

func TestToolsListAndCall(t *testing.T) {
	srv := newServer(t, nil)

	m := rpc(t, srv.URL, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	tools := m["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "echo" {
		t.Fatalf("tools = %v", tools)
	}

	m = rpc(t, srv.URL, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hello"}}}`)
	result := m["result"].(map[string]any)
	if result["isError"] != nil || result["content"].([]any)[0].(map[string]any)["text"] != "hello" {
		t.Fatalf("result = %v", result)
	}

	m = rpc(t, srv.URL, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"fail"}}}`)
	result = m["result"].(map[string]any)
	if result["isError"] != true || result["content"].([]any)[0].(map[string]any)["text"] != "it failed" {
		t.Fatalf("result = %v, want a failed tool call", result)
	}

	m = rpc(t, srv.URL, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope"}}`)
	if e, ok := m["error"].(map[string]any); !ok || e["code"] != float64(-32602) {
		t.Fatalf("answer = %v, want error -32602", m)
	}
}

func TestSignInRequiredAnswers401WithTheChallenge(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="x"`)
	})
	resp := post(t, srv.URL, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"text":"private"}}}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	if got := resp.Header.Get("WWW-Authenticate"); got != `Bearer resource_metadata="x"` {
		t.Errorf("WWW-Authenticate = %q", got)
	}
}

func TestSignInRequiredWithoutSignInIsAFailedCall(t *testing.T) {
	m := rpc(t, newServer(t, nil).URL, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"text":"private"}}}`)
	if m["result"].(map[string]any)["isError"] != true {
		t.Fatalf("answer = %v, want a failed tool call", m)
	}
}

func TestNotificationsGet202(t *testing.T) {
	resp := post(t, newServer(t, nil).URL, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusAccepted || len(body) != 0 {
		t.Fatalf("status = %d, body = %q, want 202 without body", resp.StatusCode, body)
	}
}

func TestOnlyPostIsAnswered(t *testing.T) {
	srv := newServer(t, nil)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req, _ := http.NewRequest(method, srv.URL, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s: status = %d, want 405", method, resp.StatusCode)
		}
	}
}

func TestForeignOriginIsRefused(t *testing.T) {
	srv := newServer(t, nil)
	resp := post(t, srv.URL, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Origin", "https://evil.example")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	resp = post(t, srv.URL, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Origin", "https://docs.example.org")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("own origin: status = %d, want 200", resp.StatusCode)
	}
}

func TestMalformedRequests(t *testing.T) {
	srv := newServer(t, nil)
	for body, code := range map[string]float64{
		`{not json`: -32700,
		`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`: -32700,
		`{"jsonrpc":"1.0","id":1,"method":"ping"}`:   -32600,
	} {
		m := rpc(t, srv.URL, body)
		if e, ok := m["error"].(map[string]any); !ok || e["code"] != code {
			t.Errorf("%s: answer = %v, want error %v", body, m, code)
		}
	}
}

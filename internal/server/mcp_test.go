package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// docsBuild is an upload whose build ran vitepress-plugin-llms: Markdown next to the HTML.
var docsBuild = map[string]string{
	"public/index.html":                  "home",
	"public/llms.txt":                    "# VitalAlerts\n\n- [Setup](/main/public/guide/setup.md)\n",
	"public/guide/setup.html":            "<html>setup</html>",
	"public/guide/setup.md":              "---\nurl: /main/public/guide/setup.md\n---\n# Setup\n\nInstall Node 22, then run pnpm install.\n",
	"private/index.html":                 "secret home",
	"private/clinic/escalation.html":     "<html>escalation</html>",
	"private/clinic/escalation.md":       "---\nurl: /main/private/clinic/escalation.md\n---\n# Escalation\n\nA NEWS2 score of 7 calls the doctor on duty.\n",
	"private/assets/app.aRlosz3L.js":     "secret js",
	"private/clinic/escalation-notes.md": "# Notes\n\nInternal: pnpm install needs the VPN.\n",
	"public/team/private/notes.md":       "# Team notes\n\nA public page in a folder named private.\n",
}

// mcpCall sends one JSON-RPC request to /_mcp and decodes the answer.
func (h *harness) mcpCall(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	resp := h.mcpPost(t, method, params)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status = %d, want 200", method, resp.StatusCode)
	}
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (h *harness) mcpPost(t *testing.T, method string, params any) *http.Response {
	t.Helper()
	p, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + string(p) + `}`
	resp, err := h.Client.Post(h.URL+"/_mcp", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// toolText calls a tool and returns its text and whether it reported an error.
func (h *harness) toolText(t *testing.T, name string, args map[string]any) (string, bool) {
	t.Helper()
	m := h.mcpCall(t, "tools/call", map[string]any{"name": name, "arguments": args})
	result, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("%s: answer = %v, want a result", name, m)
	}
	isError, _ := result["isError"].(bool)
	return result["content"].([]any)[0].(map[string]any)["text"].(string), isError
}

func TestMCPPublicToolsWithoutSignIn(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", docsBuild)

	m := h.mcpCall(t, "initialize", map[string]any{"protocolVersion": "2025-11-25"})
	instructions := m["result"].(map[string]any)["instructions"].(string)
	for _, want := range []string{"VitalAlerts", h.Config.PublicURL} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions = %q, lack %q", instructions, want)
		}
	}

	m = h.mcpCall(t, "tools/list", map[string]any{})
	var names []string
	for _, tool := range m["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "list_pages,read_page,search_docs" {
		t.Errorf("tools = %v", names)
	}

	text, isError := h.toolText(t, "list_pages", map[string]any{})
	if isError || !strings.Contains(text, "public/guide/setup") || strings.Contains(text, "escalation") {
		t.Errorf("list_pages = %q", text)
	}

	for _, path := range []string{"public/team/private/notes", "/main/public/team/private/notes.md"} {
		text, isError = h.toolText(t, "read_page", map[string]any{"path": path})
		if isError || !strings.Contains(text, "folder named private") {
			t.Errorf("read_page %s = %q, want the public page", path, text)
		}
	}

	text, isError = h.toolText(t, "read_page", map[string]any{"path": "public/guide/setup"})
	if isError || !strings.Contains(text, "Install Node 22") || strings.Contains(text, "url:") {
		t.Errorf("read_page = %q", text)
	}

	text, isError = h.toolText(t, "search_docs", map[string]any{"query": "pnpm install"})
	if isError || !strings.Contains(text, "public/guide/setup") || strings.Contains(text, "VPN") {
		t.Errorf("search_docs = %q", text)
	}
}

func TestMCPNeverShowsThePrivateAreaWithoutSignIn(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", docsBuild)

	// Asking for the private area answers 401, which leads the client to the sign-in.
	for _, call := range []map[string]any{
		{"name": "read_page", "arguments": map[string]any{"path": "private/clinic/escalation"}},
		{"name": "read_page", "arguments": map[string]any{"path": "/main/private/clinic/escalation.md"}},
		{"name": "list_pages", "arguments": map[string]any{"area": "private"}},
		{"name": "search_docs", "arguments": map[string]any{"query": "news2", "area": "private"}},
	} {
		resp := h.mcpPost(t, "tools/call", call)
		b := body(t, resp)
		if resp.StatusCode != http.StatusUnauthorized || strings.Contains(b, "NEWS2") {
			t.Errorf("%v: status %d, body %q; want 401 without private text", call, resp.StatusCode, b)
		}
		want := `Bearer resource_metadata="https://docs.example.org/.well-known/oauth-protected-resource/_mcp"`
		if got := resp.Header.Get("WWW-Authenticate"); got != want {
			t.Errorf("%v: WWW-Authenticate = %q, want %q", call, got, want)
		}
	}

	// Paths that only pretend to stay in the public area are refused as such.
	for _, path := range []string{
		"public/../private/clinic/escalation",
		"public/clinic/../../private/clinic/escalation.md",
		"public%2F..%2Fprivate/clinic/escalation",
	} {
		text, isError := h.toolText(t, "read_page", map[string]any{"path": path})
		if !isError || strings.Contains(text, "NEWS2") {
			t.Errorf("read_page %s = %q, want an error without private text", path, text)
		}
	}

	text, _ := h.toolText(t, "search_docs", map[string]any{"query": "news2 vpn pnpm", "area": "all"})
	if strings.Contains(text, "NEWS2") || strings.Contains(text, "VPN") || strings.Contains(text, "private/clinic") {
		t.Errorf("search_docs area all = %q", text)
	}
	if !strings.Contains(text, "sign") {
		t.Errorf("search_docs area all = %q, want a note that private needs sign-in", text)
	}
}

func TestMCPBranchParameter(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", docsBuild)
	h.upload(t, "feature-x", map[string]string{"public/a.md": "# Feature page\n\nonly on feature-x\n"})
	h.upload(t, "html-only", map[string]string{"public/index.html": "home"})

	text, isError := h.toolText(t, "list_pages", map[string]any{"branch": "feature-x"})
	if isError || !strings.Contains(text, "Feature page") {
		t.Errorf("list_pages feature-x = %q", text)
	}

	text, isError = h.toolText(t, "read_page", map[string]any{"path": "/feature-x/public/a.md"})
	if isError || !strings.Contains(text, "only on feature-x") {
		t.Errorf("read_page of a link from feature-x's llms.txt = %q, want the page", text)
	}
	text, isError = h.toolText(t, "read_page", map[string]any{"path": "/feature-x/public/a.md", "branch": "main"})
	if !isError || !strings.Contains(text, "feature-x") {
		t.Errorf("read_page with a branch that contradicts the path = %q, want an error", text)
	}
	text, _ = h.toolText(t, "read_page", map[string]any{"path": "public/index", "branch": "html-only"})
	if !strings.Contains(text, "vitepress-plugin-llms") {
		t.Errorf("read_page html-only = %q, want the plugin hint", text)
	}

	for _, branch := range []string{"html-only", "missing", "Bad_Slug"} {
		text, isError = h.toolText(t, "list_pages", map[string]any{"branch": branch})
		if !isError {
			t.Errorf("list_pages %s = %q, want an error", branch, text)
		}
	}
	text, _ = h.toolText(t, "list_pages", map[string]any{"branch": "html-only"})
	if !strings.Contains(text, "vitepress-plugin-llms") {
		t.Errorf("list_pages html-only = %q, want the plugin hint", text)
	}
}

func TestMCPSearchLimit(t *testing.T) {
	h := newHarness(t)
	files := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		files["public/"+n+".md"] = "# " + n + "\n\ntoken\n"
	}
	h.upload(t, "main", files)

	text, _ := h.toolText(t, "search_docs", map[string]any{"query": "token", "limit": 2})
	if strings.Count(text, "public/") != 2 {
		t.Errorf("search_docs limit 2 = %q", text)
	}
	text, isError := h.toolText(t, "search_docs", map[string]any{"query": "token", "limit": 99})
	if isError || strings.Count(text, "public/") != 3 {
		t.Errorf("search_docs limit 99 = %q", text)
	}
}

func TestMCPEndpointAnswersOnlyPost(t *testing.T) {
	h := newHarness(t)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req, _ := http.NewRequest(method, h.URL+"/_mcp", nil)
		resp, err := h.Client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s /_mcp: status = %d, want 405", method, resp.StatusCode)
		}
	}
}

func TestMCPToolCallIsLoggedWithoutTheQuery(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", docsBuild)

	h.toolText(t, "search_docs", map[string]any{"query": "secretword pnpm"})

	wantFields(t, h.one(t, "mcp tool", "tool", "search_docs"), map[string]any{
		"branch": "main", "area": "public", "hits": float64(1),
	})
	if strings.Contains(h.Log.String(), "secretword") {
		t.Error("log contains the search text")
	}
}

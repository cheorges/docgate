package server_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/config"
	"github.com/cheorges/docgate/internal/server"
)

// testClock is a clock the tests move forward by hand.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// harness is the one seam every behaviour test goes through: the assembled docgate handler,
// served over real HTTP, with its own data directory, clock and stand-in for GitHub.
type harness struct {
	URL    string
	Client *http.Client
	Clock  *testClock
	GitHub *fakeGitHub
	// Log holds every log line the handler wrote, as JSON.
	Log    *syncBuffer
	Config config.Config
}

func newHarness(t *testing.T, adjust ...func(*config.Config)) *harness {
	t.Helper()
	return newHarnessWithBuild(t, server.BuildInfo{}, adjust...)
}

// newHarnessWithBuild is newHarness for a server built with the given version information.
func newHarnessWithBuild(t *testing.T, build server.BuildInfo, adjust ...func(*config.Config)) *harness {
	t.Helper()
	return newHarnessWithDeps(t, build, nil, adjust...)
}

// newHarnessWithDeps is newHarnessWithBuild with an HTTP client for MCP client documents.
func newHarnessWithDeps(t *testing.T, build server.BuildInfo, httpClient *http.Client, adjust ...func(*config.Config)) *harness {
	t.Helper()

	clock := &testClock{now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}

	cfg := testConfig(t)
	for _, f := range adjust {
		f(&cfg)
	}
	github := newFakeGitHub(t, cfg)
	logs := &syncBuffer{}
	h, err := server.New(cfg, server.Deps{
		Log:        slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:        clock.Now,
		GitHub:     server.GitHubEndpoints{WebURL: github.URL, APIURL: github.URL},
		Build:      build,
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &harness{URL: srv.URL, Client: client, Clock: clock, GitHub: github, Config: cfg, Log: logs}
}

// syncBuffer is a buffer the handler's goroutines may write to while a test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// logEntries returns the log lines with message msg, decoded.
func (h *harness) logEntries(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(h.Log.String()) {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if e["msg"] == msg {
			out = append(out, e)
		}
	}
	return out
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	env := map[string]string{
		"PUBLIC_URL":           "https://docs.example.org",
		"GITHUB_CLIENT_ID":     "test-client-id",
		"GITHUB_CLIENT_SECRET": "test-client-secret",
		"ALLOWED_USERS":        "1001:alice,1002",
		"SESSION_SECRET":       "0123456789abcdef0123456789abcdef",
		"DEPLOY_TOKEN":         "deploy-token-0123456789abcdef0123",
		"DATA_DIR":             t.TempDir(),
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	return cfg
}

func (h *harness) get(t *testing.T, path string) *http.Response {
	t.Helper()
	resp, err := h.Client.Get(h.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestHealth(t *testing.T) {
	h := newHarness(t)

	resp := h.get(t, "/_health")

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestOldHealthPathIsGone(t *testing.T) {
	h := newHarness(t)

	resp := h.get(t, "/_healthz")

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

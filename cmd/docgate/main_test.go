package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// validEnv is a complete, valid configuration. Tests copy it and change one thing.
func validEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"PUBLIC_URL":           "https://docs.example.org",
		"GITHUB_CLIENT_ID":     "test-client-id",
		"GITHUB_CLIENT_SECRET": "test-client-secret",
		"ALLOWED_USERS":        "1001:alice,1002",
		"SESSION_SECRET":       "0123456789abcdef0123456789abcdef",
		"DEPLOY_TOKEN":         "deploy-token-0123456789abcdef0123",
		"DATA_DIR":             t.TempDir(),
		"LISTEN_ADDR":          "127.0.0.1:0",
	}
}

func getenvFrom(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

// syncBuffer collects what the program writes while it runs in another goroutine.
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

// runToCompletion starts the program and expects it to stop on its own, as it must when the
// configuration is rejected.
func runToCompletion(t *testing.T, args []string, env map[string]string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out syncBuffer
	code := run(ctx, args, getenvFrom(env), &out)
	if ctx.Err() != nil {
		t.Fatalf("run did not stop on its own; output:\n%s", out.String())
	}
	return code, out.String()
}

func TestStartRefusesIncompleteConfig(t *testing.T) {
	required := []string{
		"PUBLIC_URL", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET",
		"ALLOWED_USERS", "SESSION_SECRET", "DEPLOY_TOKEN",
	}
	for _, name := range required {
		t.Run("missing "+name, func(t *testing.T) {
			env := validEnv(t)
			delete(env, name)

			code, out := runToCompletion(t, nil, env)

			if code == 0 {
				t.Fatalf("exit code 0, want non-zero")
			}
			if !strings.Contains(out, name) {
				t.Errorf("output does not name %s:\n%s", name, out)
			}
		})
	}
}

func TestStartRefusesBlankSecrets(t *testing.T) {
	for _, name := range []string{"SESSION_SECRET", "DEPLOY_TOKEN"} {
		t.Run(name, func(t *testing.T) {
			env := validEnv(t)
			env[name] = strings.Repeat(" ", 40)

			code, out := runToCompletion(t, nil, env)

			if code == 0 {
				t.Fatalf("exit code 0, want non-zero")
			}
			if !strings.Contains(out, name) {
				t.Errorf("output does not name %s:\n%s", name, out)
			}
		})
	}
}

func TestStartRefusesShortSecretsWithoutPrintingThem(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{"SESSION_SECRET", "short-session-secret-31-bytes!!"},
		{"DEPLOY_TOKEN", "short-deploy-token-31-chars!!!!"},
	}
	for _, tt := range tests {
		t.Run(tt.name+"="+tt.value, func(t *testing.T) {
			env := validEnv(t)
			env[tt.name] = tt.value

			code, out := runToCompletion(t, nil, env)

			if code == 0 {
				t.Fatalf("exit code 0, want non-zero")
			}
			if !strings.Contains(out, tt.name) {
				t.Errorf("output does not name %s:\n%s", tt.name, out)
			}
			if strings.Contains(out, tt.value) {
				t.Errorf("output contains the secret value:\n%s", out)
			}
		})
	}
}

func TestStartRefusesInvalidAllowedUsers(t *testing.T) {
	for _, value := range []string{"alice", "1001:alice,abc:bob", "0", "-5", "1001,,1002", ":alice"} {
		t.Run(value, func(t *testing.T) {
			env := validEnv(t)
			env["ALLOWED_USERS"] = value

			code, out := runToCompletion(t, nil, env)

			if code == 0 {
				t.Fatalf("exit code 0, want non-zero")
			}
			if !strings.Contains(out, "ALLOWED_USERS") {
				t.Errorf("output does not name ALLOWED_USERS:\n%s", out)
			}
		})
	}
}

func TestStartRefusesOtherInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{"PUBLIC_URL", "docs.example.org"},
		{"PUBLIC_URL", "http://docs.example.org"},
		{"OAUTH_CALLBACK_URL", "/_auth/callback"},
		{"OAUTH_CALLBACK_URL", "http://docs.example.org/_auth/callback"},
		{"DEFAULT_BRANCH", "feature/x"},
		{"SESSION_TTL", "a week"},
		{"MAX_UPLOAD_BYTES", "200MB"},
		{"MAX_EXTRACTED_BYTES", "0"},
		{"MAX_FILES", "-1"},
		{"MAX_SITES", "many"},
		{"MCP_CLIENTS", "http://claude.example/client"},
		{"MCP_CLIENTS", "https://claude.example/client,not a url"},
	}
	for _, tt := range tests {
		t.Run(tt.name+"="+tt.value, func(t *testing.T) {
			env := validEnv(t)
			env[tt.name] = tt.value

			code, out := runToCompletion(t, nil, env)

			if code == 0 {
				t.Fatalf("exit code 0, want non-zero")
			}
			if !strings.Contains(out, tt.name) {
				t.Errorf("output does not name %s:\n%s", tt.name, out)
			}
		})
	}
}

// startupLine is the startup log line of a running docgate.
type startupLine struct {
	Msg            string `json:"msg"`
	Addr           string `json:"addr"`
	Version        string `json:"version"`
	PublicURL      string `json:"public_url"`
	CallbackURL    string `json:"oauth_callback_url"`
	DefaultBranch  string `json:"default_branch"`
	DataDir        string `json:"data_dir"`
	AllowedUsers   int    `json:"allowed_users"`
	SessionTTL     string `json:"session_ttl"`
	MaxUploadBytes int64  `json:"max_upload_bytes"`
	MaxExtracted   int64  `json:"max_extracted_bytes"`
	MaxFiles       int    `json:"max_files"`
	MaxSites       int    `json:"max_sites"`
}

// startServer runs the program until the test ends and returns its startup log line.
func startServer(t *testing.T, env map[string]string) (startupLine, *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	pr, pw := io.Pipe()
	var out syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, nil, getenvFrom(env), io.MultiWriter(pw, &out))
		pw.Close()
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("exit code after shutdown = %d, want 0", code)
			}
		case <-time.After(5 * time.Second):
			t.Error("run did not stop after cancel")
		}
	})

	lines := make(chan startupLine, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			var s startupLine
			if json.Unmarshal(sc.Bytes(), &s) == nil && s.Msg == "docgate started" {
				lines <- s
				break
			}
		}
		io.Copy(io.Discard, pr)
	}()

	select {
	case s := <-lines:
		return s, &out
	case code := <-done:
		t.Fatalf("run stopped with code %d before starting:\n%s", code, out.String())
	case <-time.After(5 * time.Second):
		t.Fatalf("no startup line within 5s:\n%s", out.String())
	}
	return startupLine{}, nil
}

// The session cookie is Secure, which browsers accept over plain HTTP only on the machine itself.
func TestStartAcceptsPlainHTTPOnLoopback(t *testing.T) {
	for _, publicURL := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		t.Run(publicURL, func(t *testing.T) {
			env := validEnv(t)
			env["PUBLIC_URL"] = publicURL

			s, _ := startServer(t, env)

			if s.PublicURL != publicURL {
				t.Errorf("public_url = %q, want %q", s.PublicURL, publicURL)
			}
		})
	}
}

func TestStartWithDefaults(t *testing.T) {
	env := validEnv(t)

	s, out := startServer(t, env)

	want := startupLine{
		Msg:            "docgate started",
		Addr:           s.Addr,
		Version:        "dev",
		PublicURL:      "https://docs.example.org",
		CallbackURL:    "https://docs.example.org/_auth/callback",
		DefaultBranch:  "main",
		DataDir:        env["DATA_DIR"],
		AllowedUsers:   2,
		SessionTTL:     "168h0m0s",
		MaxUploadBytes: 200_000_000,
		MaxExtracted:   1_000_000_000,
		MaxFiles:       20_000,
		MaxSites:       50,
	}
	if s != want {
		t.Errorf("startup line\n got %+v\nwant %+v", s, want)
	}
	for _, secret := range []string{env["SESSION_SECRET"], env["DEPLOY_TOKEN"], env["GITHUB_CLIENT_SECRET"]} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("log contains a secret:\n%s", out.String())
		}
	}
}

func TestStartWithEverythingSet(t *testing.T) {
	env := validEnv(t)
	maps.Copy(env, map[string]string{
		"PUBLIC_URL":          "https://docs.example.org/",
		"OAUTH_CALLBACK_URL":  "https://login.example.org/docs/callback",
		"DEFAULT_BRANCH":      "develop",
		"SESSION_TTL":         "24h",
		"MAX_UPLOAD_BYTES":    "1000",
		"MAX_EXTRACTED_BYTES": "2000",
		"MAX_FILES":           "30",
		"MAX_SITES":           "4",
		"ALLOWED_USERS":       " 1001:alice , 1002:bob ,1003 ",
	})

	s, _ := startServer(t, env)

	want := startupLine{
		Msg:            "docgate started",
		Addr:           s.Addr,
		Version:        "dev",
		PublicURL:      "https://docs.example.org",
		CallbackURL:    "https://login.example.org/docs/callback",
		DefaultBranch:  "develop",
		DataDir:        env["DATA_DIR"],
		AllowedUsers:   3,
		SessionTTL:     "24h0m0s",
		MaxUploadBytes: 1000,
		MaxExtracted:   2000,
		MaxFiles:       30,
		MaxSites:       4,
	}
	if s != want {
		t.Errorf("startup line\n got %+v\nwant %+v", s, want)
	}
}

func TestRunningServerAnswersHealth(t *testing.T) {
	s, _ := startServer(t, validEnv(t))

	resp, err := http.Get("http://" + s.Addr + "/_health")
	if err != nil {
		t.Fatalf("GET /_health: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestHealthcheckCommand(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_health" {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(healthy.Close)

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(failing.Close)

	closed := httptest.NewServer(http.NotFoundHandler())
	closedAddr := closed.Listener.Addr().String()
	closed.Close()

	tests := []struct {
		name       string
		listenAddr string
		wantZero   bool
	}{
		{"server answers 200", healthy.Listener.Addr().String(), true},
		{"server answers 503", failing.Listener.Addr().String(), false},
		{"nothing listens", closedAddr, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The healthcheck runs inside the container next to the server and needs no other
			// setting than the address.
			env := map[string]string{"LISTEN_ADDR": tt.listenAddr}

			code, out := runToCompletion(t, []string{"healthcheck"}, env)

			if (code == 0) != tt.wantZero {
				t.Errorf("exit code = %d, want zero: %v; output:\n%s", code, tt.wantZero, out)
			}
		})
	}
}

func TestHealthcheckReachesWildcardListenAddr(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(healthy.Close)
	_, port, _ := strings.Cut(healthy.Listener.Addr().String(), ":")

	for _, addr := range []string{":" + port, "0.0.0.0:" + port} {
		t.Run(addr, func(t *testing.T) {
			code, out := runToCompletion(t, []string{"healthcheck"}, map[string]string{"LISTEN_ADDR": addr})

			if code != 0 {
				t.Errorf("exit code = %d, want 0; output:\n%s", code, out)
			}
		})
	}
}

func TestStartRefusesAnotherGitHubOutsideLocalhost(t *testing.T) {
	for _, name := range []string{"GITHUB_URL", "GITHUB_API_URL"} {
		t.Run(name, func(t *testing.T) {
			env := validEnv(t)
			env[name] = "http://localhost:8081"

			code, out := runToCompletion(t, nil, env)

			if code == 0 {
				t.Fatalf("exit code 0, want non-zero")
			}
			if !strings.Contains(out, name) {
				t.Errorf("output does not name %s:\n%s", name, out)
			}
		})
	}
}

func TestLocalInstanceLogsInAtAnotherGitHub(t *testing.T) {
	env := validEnv(t)
	env["PUBLIC_URL"] = "http://localhost:8080"
	env["GITHUB_URL"] = "http://localhost:8081"
	env["GITHUB_API_URL"] = "http://localhost:8081"

	s, _ := startServer(t, env)

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get("http://" + s.Addr + "/_auth/login?next=/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Location"); !strings.HasPrefix(got, "http://localhost:8081/login/oauth/authorize?") {
		t.Errorf("login goes to %q, want the GitHub at localhost:8081", got)
	}
}

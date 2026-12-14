package server_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/cheorges/docgate/internal/config"
)

// archive builds a tar.gz holding files, path to content. Directories are created implicitly.
func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		body := files[name]
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %s: %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("tar body %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func (h *harness) put(t *testing.T, slug, token string, body io.Reader) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, h.URL+"/_api/v1/sites/"+slug, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("PUT %s: %v", slug, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func (h *harness) upload(t *testing.T, slug string, files map[string]string) *http.Response {
	t.Helper()
	return h.put(t, slug, h.Config.DeployToken, bytes.NewReader(archive(t, files)))
}

func body(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

// wantPage asserts that path answers 200 with exactly want.
func (h *harness) wantPage(t *testing.T, path, want string) {
	t.Helper()
	resp := h.get(t, path)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", path, resp.StatusCode)
	}
	if got := body(t, resp); got != want {
		t.Fatalf("GET %s: body = %q, want %q", path, got, want)
	}
}

func (h *harness) wantRedirect(t *testing.T, path string, status int, location string) {
	t.Helper()
	resp := h.get(t, path)
	if resp.StatusCode != status {
		t.Fatalf("GET %s: status = %d, want %d", path, resp.StatusCode, status)
	}
	if got := resp.Header.Get("Location"); got != location {
		t.Fatalf("GET %s: Location = %q, want %q", path, got, location)
	}
}

func (h *harness) wantStatus(t *testing.T, path string, want int) {
	t.Helper()
	if got := h.get(t, path).StatusCode; got != want {
		t.Fatalf("GET %s: status = %d, want %d", path, got, want)
	}
}

var sampleBuild = map[string]string{
	"public/index.html":       "home",
	"public/guide.html":       "guide page",
	"public/setup/index.html": "setup index",
	"public/assets/app.js":    "console.log(1)",
	"public/empty/.keep":      "",
	"private/index.html":      "secret home",
}

func TestUploadNeedsTheDeployToken(t *testing.T) {
	h := newHarness(t)
	data := archive(t, sampleBuild)

	tests := []struct {
		name   string
		header string
	}{
		{"no header", ""},
		{"wrong token", "Bearer " + strings.Repeat("x", 40)},
		{"token without Bearer", h.Config.DeployToken},
		{"token with a suffix", "Bearer " + h.Config.DeployToken + "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, h.URL+"/_api/v1/sites/main", bytes.NewReader(data))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			resp, err := h.Client.Do(req)
			if err != nil {
				t.Fatalf("PUT: %v", err)
			}
			resp.Body.Close()

			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
			h.wantStatus(t, "/main/public/", http.StatusNotFound)
		})
	}
}

func TestUploadRejectsInvalidSlugs(t *testing.T) {
	h := newHarness(t)
	for _, slug := range []string{"Main", "_api", "-x", "feature%2Fx", "a.b", strings.Repeat("a", 64)} {
		t.Run(slug, func(t *testing.T) {
			resp := h.upload(t, slug, sampleBuild)

			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
		})
	}
	resp := h.upload(t, strings.Repeat("a", 63), sampleBuild)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("63-character slug: status = %d, want 201", resp.StatusCode)
	}
}

func TestUploadThenReadPublicArea(t *testing.T) {
	h := newHarness(t)

	resp := h.upload(t, "feature-x", sampleBuild)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first upload: status = %d, want 201", resp.StatusCode)
	}

	h.wantPage(t, "/feature-x/public/", "home")
	h.wantPage(t, "/feature-x/public/index.html", "home")
	h.wantPage(t, "/feature-x/public/guide", "guide page")
	h.wantPage(t, "/feature-x/public/guide.html", "guide page")
	h.wantPage(t, "/feature-x/public/setup/", "setup index")
	h.wantRedirect(t, "/feature-x/public/setup", http.StatusMovedPermanently, "/feature-x/public/setup/")
	h.wantStatus(t, "/feature-x/public/guide/", http.StatusNotFound)
	h.wantPage(t, "/feature-x/public/assets/app.js", "console.log(1)")
	h.wantStatus(t, "/feature-x/public/missing", http.StatusNotFound)
	h.wantStatus(t, "/feature-x/public/empty/", http.StatusNotFound) // no directory listing
	h.wantStatus(t, "/other/public/", http.StatusNotFound)
}

func TestPublicAreaWithoutTrailingSlashRedirects(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	h.wantRedirect(t, "/main/public", http.StatusMovedPermanently, "/main/public/")
}

func TestPrivateAreaWithoutSessionRedirectsToLogin(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", map[string]string{
		"private/index.html":                             "secret home",
		"private/assets/app.js":                          "secret script",
		"private/assets/chunks/@localSearchIndexroot.js": "secret index",
	})

	for _, path := range []string{
		"/main/private/",
		"/main/private/index.html",
		"/main/private/assets/app.js",
		"/main/private/assets/chunks/@localSearchIndexroot.js",
		"/main/private/missing",
		"/main/private",
		"/unknown/private/",
		"/unknown/private/assets/app.js",
	} {
		t.Run(path, func(t *testing.T) {
			resp := h.get(t, path)
			if resp.StatusCode != http.StatusFound {
				t.Fatalf("status = %d, want 302", resp.StatusCode)
			}
			want := "/_auth/login?next=" + url.QueryEscape(path)
			if got := resp.Header.Get("Location"); got != want {
				t.Fatalf("Location = %q, want %q", got, want)
			}
			if b := body(t, resp); strings.Contains(b, "secret") {
				t.Fatalf("body leaks private content: %q", b)
			}
		})
	}
}

func TestSecondUploadReplacesTheSite(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	resp := h.upload(t, "main", map[string]string{"public/index.html": "home v2"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second upload: status = %d, want 200", resp.StatusCode)
	}

	h.wantPage(t, "/main/public/", "home v2")
	h.wantStatus(t, "/main/public/guide", http.StatusNotFound)
}

func TestUploadAcceptsDotSlashPrefix(t *testing.T) {
	h := newHarness(t)

	resp := h.upload(t, "main", map[string]string{"./public/index.html": "dotted"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}

	h.wantPage(t, "/main/public/", "dotted")
}

func TestUploadWithoutPublicAreaLeavesItMissing(t *testing.T) {
	h := newHarness(t)

	h.upload(t, "main", map[string]string{"private/index.html": "only private"})

	h.wantStatus(t, "/main/public/", http.StatusNotFound)
}

func TestBrokenArchiveKeepsThePreviousSite(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	for name, data := range map[string][]byte{
		"not gzip":      []byte("plain text"),
		"truncated":     archive(t, sampleBuild)[:40],
		"path escapes":  archive(t, map[string]string{"public/../../escape.html": "x"}),
		"absolute path": archive(t, map[string]string{"/public/index.html": "x"}),
	} {
		t.Run(name, func(t *testing.T) {
			resp := h.put(t, "main", h.Config.DeployToken, bytes.NewReader(data))

			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
			h.wantPage(t, "/main/public/", "home")
		})
	}
}

func TestRootRedirectsToDefaultBranch(t *testing.T) {
	tests := []struct {
		name   string
		branch string
		want   string
	}{
		{"default", "", "/main/public/"},
		{"configured", "develop", "/develop/public/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, func(c *config.Config) {
				if tt.branch != "" {
					c.DefaultBranch = tt.branch
				}
			})

			resp := h.get(t, "/")

			if resp.StatusCode != http.StatusFound {
				t.Fatalf("status = %d, want 302", resp.StatusCode)
			}
			if loc := resp.Header.Get("Location"); loc != tt.want {
				t.Fatalf("Location = %q, want %q", loc, tt.want)
			}
		})
	}
}

// slowBody hands out data only as the test releases it, so a request can be held mid-upload.
type slowBody struct {
	data    []byte
	started chan struct{} // closed once the first bytes went out
	release chan struct{}
	sent    bool
}

func (b *slowBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		n := copy(p, b.data[:10])
		b.data = b.data[n:]
		close(b.started)
		return n, nil
	}
	<-b.release
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, nil
}

func TestReadersSeeTheOldSiteWhileAnUploadRuns(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	slow := &slowBody{
		data:    archive(t, map[string]string{"public/index.html": "home v2"}),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(slow.release) }) }
	t.Cleanup(release) // never leave the upload hanging when an assertion stops the test early
	done := make(chan int, 1)
	go func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, h.URL+"/_api/v1/sites/main", slow)
		if err != nil {
			done <- 0
			return
		}
		req.Header.Set("Authorization", "Bearer "+h.Config.DeployToken)
		resp, err := h.Client.Do(req)
		if err != nil {
			done <- 0
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()

	<-slow.started // the server is now reading the new archive and waits for the rest
	h.wantPage(t, "/main/public/", "home")
	h.wantPage(t, "/main/public/guide", "guide page")

	release()
	if code := <-done; code != http.StatusOK {
		t.Fatalf("upload status = %d, want 200", code)
	}
	h.wantPage(t, "/main/public/", "home v2")
}

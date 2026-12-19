package server_test

import (
	"net/http"
	"strings"
	"testing"
)

var vitepressBuild = map[string]string{
	"public/index.html":                                      "home",
	"public/guide.html":                                      "guide",
	"public/404.html":                                        "docs 404",
	"public/assets/app.aRlosz3L.js":                          "script",
	"public/assets/style.DzvzemFn.css":                       "css",
	"public/assets/guide.md.Di2vIUpA.lean.js":                "lean page",
	"public/assets/chunks/@localSearchIndexroot.BYj_oED-.js": "search index",
	"public/assets/inter-latin-400-normal.C38fXH4l.woff2":    "font",
	"public/assets/logo.png":                                 "own file without hash",
	"public/assets/jquery.combined.js":                       "word, not a hash",
	"public/assets/report.20261213.pdf":                      "date, not a hash",
	"public/assets/notes.abcdefgh.txt":                       "lowercase, not a hash",
	"public/hashmap.json":                                    "{}",
	"public/logo.svg":                                        "<svg/>",
	"private/index.html":                                     "secret home",
	"private/assets/app.Cd2xY9kL.js":                         "secret script",
	"private/assets/logo.png":                                "secret logo",
	"private/404.html":                                       "secret 404",
}

func TestCacheHeaders(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", vitepressBuild)
	h.upload(t, "bare", map[string]string{"private/index.html": "bare secret"})
	sess := h.sessionFor(t, alice)

	tests := []struct {
		path string
		want string
	}{
		{"/main/public/assets/app.aRlosz3L.js", "public, max-age=31536000, immutable"},
		{"/main/public/assets/style.DzvzemFn.css", "public, max-age=31536000, immutable"},
		{"/main/public/assets/guide.md.Di2vIUpA.lean.js", "public, max-age=31536000, immutable"},
		{"/main/public/assets/chunks/@localSearchIndexroot.BYj_oED-.js", "public, max-age=31536000, immutable"},
		{"/main/public/assets/inter-latin-400-normal.C38fXH4l.woff2", "public, max-age=31536000, immutable"},
		{"/main/public/assets/logo.png", "no-cache"},
		{"/main/public/assets/jquery.combined.js", "no-cache"},
		{"/main/public/assets/report.20261213.pdf", "no-cache"},
		{"/main/public/assets/notes.abcdefgh.txt", "no-cache"},
		{"/main/public/", "no-cache"},
		{"/main/public/guide", "no-cache"},
		{"/main/public/guide.html", "no-cache"},
		{"/main/public/hashmap.json", "no-cache"},
		{"/main/public/logo.svg", "no-cache"},
		{"/main/public/missing", "no-cache"},
		{"/main/private/assets/app.Cd2xY9kL.js", "private, max-age=31536000, immutable"},
		{"/main/private/assets/logo.png", "private, no-cache"},
		{"/main/private/", "private, no-cache"},
		{"/main/private/missing", "private, no-cache"},
		{"/main/private/setup", "private, no-cache"},
		{"/main/private", "private, no-cache"},
		{"/bare/private/missing", "private, no-store"},
		{"/unknown/private/", "private, no-store"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp := h.getWith(t, tt.path, sess)
			if got := resp.Header.Get("Cache-Control"); got != tt.want {
				t.Fatalf("Cache-Control = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", vitepressBuild)

	for _, path := range []string{
		"/", "/main/public/", "/main/public/missing", "/main/private/", "/_health", "/_info",
		"/_api/v1/sites", "/_auth/login?next=/", "/_auth/logout", "/nothing/here",
	} {
		t.Run(path, func(t *testing.T) {
			resp := h.get(t, path)
			for name, want := range map[string]string{
				"X-Content-Type-Options": "nosniff",
				"Referrer-Policy":        "no-referrer",
				"X-Frame-Options":        "DENY",
			} {
				if got := resp.Header.Get(name); got != want {
					t.Fatalf("%s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestMissingPageShowsTheAreasOwn404(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", vitepressBuild)
	h.upload(t, "bare", map[string]string{"public/index.html": "bare home", "private/index.html": "bare secret"})
	sess := h.sessionFor(t, alice)

	tests := []struct {
		path string
		want string // the area's own 404.html; empty for docgate's own page
	}{
		{"/main/public/missing", "docs 404"},
		{"/main/public/deep/missing/page", "docs 404"},
		{"/main/private/missing", "secret 404"},
		{"/bare/public/missing", ""},
		{"/bare/private/missing", ""},
		{"/unknown/public/", ""},
		{"/unknown/private/", ""},
		{"/Bad_Slug/public", ""},
		{"/nothing/here", ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp := h.getWith(t, tt.path, sess)
			b := body(t, resp)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Fatalf("Content-Type = %q, want text/html", ct)
			}
			if tt.want != "" && b != tt.want {
				t.Fatalf("body = %q, want the area's 404.html %q", b, tt.want)
			}
			if tt.want == "" && (!strings.Contains(b, "<html") || strings.Contains(b, "404 page not found")) {
				t.Fatalf("body = %q, want docgate's own 404 page", b)
			}
		})
	}
}

func TestPublic404PageDoesNotLeakTheNameOfPrivateContent(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", vitepressBuild)

	resp := h.get(t, "/main/public/missing")

	if b := body(t, resp); strings.Contains(b, "secret") {
		t.Fatalf("public 404 shows private content: %q", b)
	}
}

// rawGet sends path exactly as written, without the client cleaning or re-encoding it.
func (h *harness) rawGet(t *testing.T, rawPath string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.URL.Opaque = rawPath
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", rawPath, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestAddressesDoNotLeaveTheirArea(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", vitepressBuild)
	h.upload(t, "other", map[string]string{"public/index.html": "other home"})

	for _, path := range []string{
		"/main/public/../private/",
		"/main/public/../private/index.html",
		"/main/public/../../other/public/",
		"/main/public/./guide",
		"/main/public/..%2fprivate/index.html",
		"/main/public/%2e%2e/private/index.html",
		"/main/public/%2e%2e%2fprivate%2findex.html",
		"/main/public/%2E%2E%2Fprivate%2Findex.html",
		"/main/public/.%2e/.%2e/other/public/index.html",
		"/main/public/%2e%2e%2f%2e%2e%2fother%2fpublic%2findex.html",
		"/main/public/..%5cprivate%5cindex.html",
		"/main/public/%252e%252e%252fprivate%252findex.html",
		"/main/public/assets/..%2f..%2f..%2f..%2f..%2f..%2fetc%2fpasswd",
		"/main/public/%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2fetc%2fpasswd",
	} {
		t.Run(path, func(t *testing.T) {
			resp := h.rawGet(t, path)
			b := body(t, resp)
			if strings.Contains(b, "secret") || strings.Contains(b, "other home") || strings.Contains(b, "root:") {
				t.Fatalf("status %d, body leaks content from outside the area: %q", resp.StatusCode, b)
			}
			if resp.StatusCode == http.StatusOK && b != "home" && b != "docs 404" {
				t.Fatalf("status 200 with %q", b)
			}
			if resp.StatusCode != http.StatusNotFound || b != "docs 404" && !strings.Contains(b, "<html") {
				t.Fatalf("status %d %q (Location %q), want 404", resp.StatusCode, b, resp.Header.Get("Location"))
			}
		})
	}
}

func TestFilesWithoutHashAreFreshAfterEveryUpload(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", map[string]string{"public/assets/logo.png": "logo v1"})
	etag := h.get(t, "/main/public/assets/logo.png").Header.Get("ETag")
	if etag == "" {
		t.Fatal("no ETag on a file without hash")
	}

	again := h.getWithHeader(t, "/main/public/assets/logo.png", "If-None-Match", etag)
	if again.StatusCode != http.StatusNotModified {
		t.Fatalf("same upload: status = %d, want 304", again.StatusCode)
	}

	// The next upload lands within the same second, which Last-Modified cannot tell apart.
	h.upload(t, "main", map[string]string{"public/assets/logo.png": "logo v2"})
	after := h.getWithHeader(t, "/main/public/assets/logo.png", "If-None-Match", etag)
	if after.StatusCode != http.StatusOK || body(t, after) != "logo v2" {
		t.Fatalf("after a new upload: status = %d, want 200 with the new file", after.StatusCode)
	}
}

func (h *harness) getWithHeader(t *testing.T, path, name, value string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set(name, value)
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestDocgatesOwn404PageShowsLogoNameAndInfoLink(t *testing.T) {
	h := newHarness(t)

	for _, path := range []string{"/nothing/here", "/unknown/public/", "/main/public/"} {
		t.Run(path, func(t *testing.T) {
			resp := h.get(t, path)
			b := body(t, resp)

			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", resp.StatusCode)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "private, no-store" {
				t.Errorf("Cache-Control = %q, want private, no-store", cc)
			}
			wantIn(t, b, "<svg", "<h1>docgate</h1>", "Docs for every branch, open to all or only to your team.", "404", "nothing behind it", `<a href="/_info">About docgate</a>`)
		})
	}
}

func TestDocgatesPagesAreLightOnly(t *testing.T) {
	h := newHarness(t)

	for _, path := range []string{"/nothing/here", "/_info"} {
		t.Run(path, func(t *testing.T) {
			b := body(t, h.get(t, path))
			wantIn(t, b, "color-scheme: light;")
			wantNotIn(t, b, "prefers-color-scheme", "light dark")
		})
	}
}

package server_test

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/cheorges/docgate/internal/server"
)

// infoBody fetches /_info from a server built with build and returns its body.
func infoBody(t *testing.T, build server.BuildInfo) string {
	t.Helper()
	h := newHarnessWithBuild(t, build)
	resp := h.get(t, "/_info")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

func wantIn(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("body lacks %q", w)
		}
	}
}

func wantNotIn(t *testing.T, body string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(body, u) {
			t.Errorf("body contains %q", u)
		}
	}
}

func TestInfoPage(t *testing.T) {
	body := infoBody(t, server.BuildInfo{Version: "0.1.0", Commit: "3f9c2ab9e1d0", Date: "2026-12-15"})

	wantIn(t, body, "docgate", "0.1.0", "3f9c2ab", "2026-12-15", "<svg",
		`href="https://github.com/cheorges/docgate"`, `href="https://cheorges.github.io/docgate/"`)
	wantNotIn(t, body, "3f9c2ab9")
}

func TestInfoPageWithoutBuildInfo(t *testing.T) {
	body := infoBody(t, server.BuildInfo{})

	wantIn(t, body, ">dev<")
	wantNotIn(t, body, "Commit", "Built")
}

func TestInfoPageShortCommit(t *testing.T) {
	body := infoBody(t, server.BuildInfo{Commit: "abc"})

	wantIn(t, body, ">abc<")
}

func TestInfoPageEscapesBuildInfo(t *testing.T) {
	body := infoBody(t, server.BuildInfo{Version: "<b>x</b>"})

	wantIn(t, body, "&lt;b&gt;x&lt;/b&gt;")
	wantNotIn(t, body, "<b>x")
}

func TestInfoPageHead(t *testing.T) {
	h := newHarness(t)

	req, err := http.NewRequest(http.MethodHead, h.URL+"/_info", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("HEAD /_info: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestEmbeddedLogoMatchesSite(t *testing.T) {
	embedded, err := os.ReadFile("logo.svg")
	if err != nil {
		t.Fatalf("read embedded logo: %v", err)
	}
	site, err := os.ReadFile("../../site/public/logo.svg")
	if err != nil {
		t.Fatalf("read site logo: %v", err)
	}
	if !bytes.Equal(embedded, site) {
		t.Fatal("internal/server/logo.svg differs from site/public/logo.svg; copy the site's logo")
	}
}

func TestInfoPageShowsTheMCPAddress(t *testing.T) {
	body := infoBody(t, server.BuildInfo{})

	wantIn(t, body, "<code>https://docs.example.org/_mcp</code>")
}

func TestInfoPageShowsTheTagline(t *testing.T) {
	body := infoBody(t, server.BuildInfo{})

	wantIn(t, body, "Docs for every branch, open to all or only to your team.")
}

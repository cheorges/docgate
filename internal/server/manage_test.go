package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/config"
)

func (h *harness) apiRequest(t *testing.T, method, path, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, h.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestDeleteRemovesTheSiteAndAllItsReleases(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "feature-x", sampleBuild)
	h.Clock.Advance(time.Minute)
	h.upload(t, "feature-x", sampleBuild)
	h.upload(t, "main", sampleBuild)

	resp := h.apiRequest(t, http.MethodDelete, "/_api/v1/sites/feature-x", h.Config.DeployToken)

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	h.wantStatus(t, "/feature-x/public/", http.StatusNotFound)
	if n := releasesOf(t, h, "feature-x"); n != 0 {
		t.Fatalf("releases of feature-x = %d, want 0", n)
	}
	h.wantPage(t, "/main/public/", "home")
}

func TestDeleteOfUnknownSlugIs404(t *testing.T) {
	h := newHarness(t)

	resp := h.apiRequest(t, http.MethodDelete, "/_api/v1/sites/nothing", h.Config.DeployToken)

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestDeleteRejectsInvalidSlug(t *testing.T) {
	h := newHarness(t)

	resp := h.apiRequest(t, http.MethodDelete, "/_api/v1/sites/_api", h.Config.DeployToken)

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestManagementNeedsTheDeployToken(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	for _, tt := range []struct{ method, path string }{
		{http.MethodDelete, "/_api/v1/sites/main"},
		{http.MethodGet, "/_api/v1/sites"},
	} {
		for _, token := range []string{"", "wrong-token-0123456789abcdef012345"} {
			t.Run(tt.method+" token="+token, func(t *testing.T) {
				resp := h.apiRequest(t, tt.method, tt.path, token)
				if resp.StatusCode != http.StatusUnauthorized {
					t.Fatalf("status = %d, want 401", resp.StatusCode)
				}
			})
		}
	}
	h.wantPage(t, "/main/public/", "home")
}

type siteList struct {
	Sites []struct {
		Slug       string    `json:"slug"`
		UploadedAt time.Time `json:"uploaded_at"`
	} `json:"sites"`
}

func TestListShowsSlugsWithTheirLastUpload(t *testing.T) {
	h := newHarness(t)
	start := h.Clock.Now()
	h.upload(t, "main", sampleBuild)
	h.Clock.Advance(time.Hour)
	h.upload(t, "feature-x", sampleBuild)
	h.Clock.Advance(time.Hour)
	h.upload(t, "main", sampleBuild)

	resp := h.apiRequest(t, http.MethodGet, "/_api/v1/sites", h.Config.DeployToken)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var got siteList
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Sites) != 2 {
		t.Fatalf("sites = %+v, want 2", got.Sites)
	}
	want := []struct {
		slug string
		at   time.Time
	}{
		{"feature-x", start.Add(time.Hour)},
		{"main", start.Add(2 * time.Hour)},
	}
	for i, w := range want {
		if got.Sites[i].Slug != w.slug || !got.Sites[i].UploadedAt.Equal(w.at) {
			t.Errorf("site %d = %s at %s, want %s at %s", i, got.Sites[i].Slug, got.Sites[i].UploadedAt, w.slug, w.at)
		}
	}
}

func TestListOfNoSitesIsEmpty(t *testing.T) {
	h := newHarness(t)

	resp := h.apiRequest(t, http.MethodGet, "/_api/v1/sites", h.Config.DeployToken)

	var got siteList
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Sites == nil || len(got.Sites) != 0 {
		t.Fatalf("sites = %#v, want an empty list", got.Sites)
	}
}

func TestDeletedSlugFreesItsPlaceUnderMaxSites(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.MaxSites = 1 })
	h.upload(t, "one", sampleBuild)

	h.apiRequest(t, http.MethodDelete, "/_api/v1/sites/one", h.Config.DeployToken)

	if resp := h.upload(t, "two", sampleBuild); resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
}

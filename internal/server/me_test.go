package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/config"
)

func TestMeTellsThePageWhoIsLoggedIn(t *testing.T) {
	h := newHarness(t)
	sess := h.sessionFor(t, alice)

	resp := h.getWith(t, "/_auth/me", sess)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want none: only this host's pages may read who is logged in", acao)
	}
	var me struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if me.ID != alice.ID || me.Login != alice.Login || me.AvatarURL != "https://avatars.githubusercontent.com/u/1001" {
		t.Fatalf("me = %+v, want alice with her avatar", me)
	}
}

func TestMeShowsThePictureGitHubReported(t *testing.T) {
	for name, tc := range map[string]struct{ reported, want string }{
		"github":             {"https://avatars.githubusercontent.com/u/1001?v=4", "https://avatars.githubusercontent.com/u/1001?v=4"},
		"mock on localhost":  {"http://localhost:8081/avatars/1001", "http://localhost:8081/avatars/1001"},
		"http elsewhere":     {"http://pictures.example.org/1001", "https://avatars.githubusercontent.com/u/1001"},
		"script":             {"javascript:alert(1)", "https://avatars.githubusercontent.com/u/1001"},
		"credentials in url": {"https://user:pw@pictures.example.org/1001", "https://avatars.githubusercontent.com/u/1001"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			sess := h.sessionFor(t, account{ID: alice.ID, Login: alice.Login, AvatarURL: tc.reported})

			resp := h.getWith(t, "/_auth/me", sess)

			var me struct {
				AvatarURL string `json:"avatar_url"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if me.AvatarURL != tc.want {
				t.Fatalf("avatar_url = %q, want %q", me.AvatarURL, tc.want)
			}
		})
	}
}

func TestMeWithoutAValidSessionIsUnauthorized(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.SessionTTL = time.Hour })
	sess := h.sessionFor(t, alice)
	removed := newHarness(t, func(c *config.Config) { c.AllowedUsers = []config.User{{ID: bob.ID}} })

	for name, tc := range map[string]struct {
		h       *harness
		cookies []*http.Cookie
		before  func()
	}{
		"no cookie":       {h: h},
		"forged cookie":   {h: h, cookies: []*http.Cookie{{Name: "docgate_session", Value: "not-a-session"}}},
		"account removed": {h: removed, cookies: []*http.Cookie{sess}},
		"expired":         {h: h, cookies: []*http.Cookie{sess}, before: func() { h.Clock.Advance(time.Hour) }},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.before != nil {
				tc.before()
			}
			resp := tc.h.getWith(t, "/_auth/me", tc.cookies...)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (a fetch from a page must not follow a redirect to GitHub)", resp.StatusCode)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
		})
	}
}

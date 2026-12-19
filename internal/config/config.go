// Package config reads docgate's settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// SlugPattern is the form every branch name takes in an address.
var SlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// User is a GitHub account allowed into the private area. Only ID decides; Name is a label
// for whoever reads the configuration.
type User struct {
	ID   int64
	Name string
}

// Config holds every setting docgate reads at startup.
type Config struct {
	PublicURL          string
	OAuthCallbackURL   string
	GitHubClientID     string
	GitHubClientSecret string
	AllowedUsers       []User
	SessionSecret      []byte
	DeployToken        string
	DefaultBranch      string
	SessionTTL         time.Duration
	MaxUploadBytes     int64
	MaxExtractedBytes  int64
	MaxFiles           int
	MaxSites           int
	ListenAddr         string
	DataDir            string
	// MCPClients are the client ID URLs of the MCP clients that may ask for a sign-in.
	MCPClients []string
	// GitHubURL serves the OAuth login, GitHubAPIURL the REST API. Other addresses than
	// GitHub's own are for a local stand-in, such as the demo's mock.
	GitHubURL    string
	GitHubAPIURL string
}

// GitHub's own addresses, the defaults of GitHubURL and GitHubAPIURL.
const (
	DefaultGitHubURL    = "https://github.com"
	DefaultGitHubAPIURL = "https://api.github.com"
)

// ClaudeCodeClient is the client ID Claude Code signs in to MCP servers with.
const ClaudeCodeClient = "https://claude.ai/oauth/claude-code-client-metadata"

const (
	minSessionSecretBytes = 32
	minDeployTokenChars   = 32
)

// Load reads the settings through getenv and reports every problem at once. Messages name
// the setting but never repeat a secret's value.
func Load(getenv func(string) string) (Config, error) {
	l := loader{getenv: getenv}
	cfg := Config{
		PublicURL:          strings.TrimRight(l.absoluteURL("PUBLIC_URL", true), "/"),
		GitHubClientID:     l.required("GITHUB_CLIENT_ID"),
		GitHubClientSecret: l.required("GITHUB_CLIENT_SECRET"),
		AllowedUsers:       l.users("ALLOWED_USERS"),
		SessionSecret:      []byte(l.secret("SESSION_SECRET", minSessionSecretBytes, byteLen, "bytes")),
		DeployToken:        l.secret("DEPLOY_TOKEN", minDeployTokenChars, utf8.RuneCountInString, "characters"),
		DefaultBranch:      l.slug("DEFAULT_BRANCH", "main"),
		SessionTTL:         l.duration("SESSION_TTL", 168*time.Hour),
		MaxUploadBytes:     l.positiveInt("MAX_UPLOAD_BYTES", 200_000_000),
		MaxExtractedBytes:  l.positiveInt("MAX_EXTRACTED_BYTES", 1_000_000_000),
		MaxFiles:           int(l.positiveInt("MAX_FILES", 20_000)),
		MaxSites:           int(l.positiveInt("MAX_SITES", 50)),
		ListenAddr:         l.optional("LISTEN_ADDR", ":8080"),
		DataDir:            l.optional("DATA_DIR", "/data"),
		MCPClients:         l.httpsURLs("MCP_CLIENTS", ClaudeCodeClient),
	}
	cfg.GitHubURL = l.gitHubURL("GITHUB_URL", DefaultGitHubURL, cfg.PublicURL)
	cfg.GitHubAPIURL = l.gitHubURL("GITHUB_API_URL", DefaultGitHubAPIURL, cfg.PublicURL)
	cfg.OAuthCallbackURL = l.absoluteURL("OAUTH_CALLBACK_URL", false)
	if cfg.OAuthCallbackURL == "" && cfg.PublicURL != "" {
		cfg.OAuthCallbackURL = cfg.PublicURL + "/_auth/callback"
	}

	if len(l.problems) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(l.problems...))
	}
	return cfg, nil
}

func byteLen(s string) int { return len(s) }

// loader collects problems while the settings are read, so one start reports all of them.
type loader struct {
	getenv   func(string) string
	problems []error
}

func (l *loader) fail(name, format string, args ...any) {
	l.problems = append(l.problems, fmt.Errorf("%s: "+format, append([]any{name}, args...)...))
}

func (l *loader) value(name string) string {
	return strings.TrimSpace(l.getenv(name))
}

func (l *loader) required(name string) string {
	v := l.value(name)
	if v == "" {
		l.fail(name, "is required")
	}
	return v
}

func (l *loader) optional(name, fallback string) string {
	if v := l.value(name); v != "" {
		return v
	}
	return fallback
}

func (l *loader) secret(name string, minLen int, length func(string) int, unit string) string {
	v := l.getenv(name)
	// A secret is used exactly as given, but one made only of whitespace counts as missing.
	if strings.TrimSpace(v) == "" {
		l.fail(name, "is required")
		return ""
	}
	if length(v) < minLen {
		l.fail(name, "must be at least %d %s long", minLen, unit)
	}
	return v
}

func (l *loader) absoluteURL(name string, required bool) string {
	v := l.value(name)
	if v == "" {
		if required {
			l.fail(name, "is required")
		}
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		l.fail(name, "must be an absolute http or https URL")
		return ""
	}
	// The session cookie is Secure: over plain HTTP a browser drops it, except on the machine
	// itself, and the sign-in would end on the sign-in page again without an error.
	if u.Scheme == "http" && !isLoopback(u.Hostname()) {
		l.fail(name, "must use https (http works only for localhost); put a reverse proxy with HTTPS in front of docgate")
		return ""
	}
	return v
}

// gitHubURL reads an address of GitHub. Another address than GitHub's own is accepted only
// when docgate itself runs on localhost, so an installation cannot hand its logins to a
// stand-in by mistake.
func (l *loader) gitHubURL(name, fallback, publicURL string) string {
	v := strings.TrimRight(l.absoluteURL(name, false), "/")
	if v == "" || v == fallback {
		return fallback
	}
	if u, err := url.Parse(publicURL); err != nil || !isLoopback(u.Hostname()) {
		l.fail(name, "may differ from %s only when PUBLIC_URL is a localhost address", fallback)
		return fallback
	}
	return v
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (l *loader) users(name string) []User {
	v := l.value(name)
	if v == "" {
		l.fail(name, "is required")
		return nil
	}
	entries := strings.Split(v, ",")
	users := make([]User, 0, len(entries))
	for i, entry := range entries {
		idText, label, _ := strings.Cut(strings.TrimSpace(entry), ":")
		id, err := strconv.ParseInt(idText, 10, 64)
		if err != nil || id <= 0 {
			l.fail(name, "entry %d must be <github-account-id>[:<name>] with a positive number", i+1)
			continue
		}
		users = append(users, User{ID: id, Name: strings.TrimSpace(label)})
	}
	return users
}

// httpsURLs reads a comma-separated list of https URLs; an empty value means fallback.
func (l *loader) httpsURLs(name, fallback string) []string {
	v := l.optional(name, fallback)
	var urls []string
	for i, entry := range strings.Split(v, ",") {
		entry = strings.TrimSpace(entry)
		u, err := url.Parse(entry)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			l.fail(name, "entry %d must be an https URL", i+1)
			continue
		}
		urls = append(urls, entry)
	}
	return urls
}

func (l *loader) slug(name, fallback string) string {
	v := l.optional(name, fallback)
	if !SlugPattern.MatchString(v) {
		l.fail(name, "must be a slug matching %s", SlugPattern)
	}
	return v
}

func (l *loader) duration(name string, fallback time.Duration) time.Duration {
	v := l.value(name)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		l.fail(name, "must be a positive duration such as 168h")
		return 0
	}
	return d
}

func (l *loader) positiveInt(name string, fallback int64) int64 {
	return l.integer(name, fallback, 1, "must be a positive whole number")
}

func (l *loader) nonNegativeInt(name string, fallback int64) int64 {
	return l.integer(name, fallback, 0, "must be zero or a positive whole number")
}

func (l *loader) integer(name string, fallback, minimum int64, rule string) int64 {
	v := l.value(name)
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < minimum {
		l.fail(name, rule)
		return 0
	}
	return n
}

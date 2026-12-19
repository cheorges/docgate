package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/cheorges/docgate/internal/config"
	"github.com/cheorges/docgate/internal/markdown"
	"github.com/cheorges/docgate/internal/mcp"
	"github.com/cheorges/docgate/internal/site"
)

// Search results per call: the default and the most a caller may ask for.
const (
	defaultSearchHits = 10
	maxSearchHits     = 25
)

// areaAll asks for every area the caller may read.
const areaAll = "all"

var errPrivateNeedsSignIn = fmt.Errorf("the private area needs sign-in: %w", mcp.ErrSignInRequired)

// mcpRoutes serves the docs to AI tools at /_mcp. The endpoint answers POST only; GET and
// DELETE are registered so they get 405 instead of docgate's 404 page.
func (s *server) mcpRoutes(r *routes) {
	h := &mcp.Handler{
		Name:         "docgate",
		Version:      s.version(),
		Origin:       origin(s.cfg.PublicURL),
		Instructions: s.mcpInstructions,
		Tools:        s.mcpTools,
	}
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		r.handle(method+" /_mcp", h.ServeHTTP)
	}
}

func (s *server) version() string {
	if s.build.Version == "" {
		return "dev"
	}
	return s.build.Version
}

// origin returns scheme and host of an address, the form browsers send in an Origin header.
func origin(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Scheme + "://" + u.Host
}

// readableAreas are the areas the request's caller may read over MCP.
func (s *server) readableAreas(*http.Request) []string {
	return []string{site.Public}
}

func (s *server) mcpInstructions(*http.Request) string {
	subject := "the documentation"
	if root, err := s.sites.Area(s.cfg.DefaultBranch, site.Public); err == nil {
		if t := markdown.SiteTitle(markdown.Area{Name: site.Public, Root: root}); t != "" {
			subject = "the documentation of " + t
		}
		root.Close()
	}
	return fmt.Sprintf("This server gives %s served by docgate at %s. "+
		"Every tool reads one branch, %q unless you name another, and one area: "+
		"\"public\" needs no sign-in, \"private\" needs the user to sign in with GitHub. "+
		"Cite the page path when you answer from a page.",
		subject, s.cfg.PublicURL, s.cfg.DefaultBranch)
}

func (s *server) mcpTools(*http.Request) []mcp.Tool {
	branch := map[string]any{"type": "string", "description": "Branch as it appears in the docs address, e.g. main or feature-login. Default: " + s.cfg.DefaultBranch + "."}
	area := map[string]any{"type": "string", "enum": []string{site.Public, site.Private, areaAll},
		"description": "Which part of the docs: public (default), private (needs sign-in) or all you may read."}
	return []mcp.Tool{
		{
			Name:        "list_pages",
			Description: "List the pages of a branch's docs with path and title.",
			InputSchema: objectSchema(map[string]any{"branch": branch, "area": area}),
			Call:        s.listPages,
		},
		{
			Name: "read_page",
			Description: "Read one page as Markdown. path is a page path from list_pages or search_docs, e.g. " +
				"public/guide/setup, or a link from llms.txt such as /main/public/guide/setup.md.",
			InputSchema: objectSchema(map[string]any{"path": map[string]any{"type": "string"}, "branch": branch}, "path"),
			Call:        s.readPage,
		},
		{
			Name:        "search_docs",
			Description: "Search a branch's docs for words; returns matching pages, best first, with a snippet.",
			InputSchema: objectSchema(map[string]any{
				"query":  map[string]any{"type": "string", "description": "Words to look for."},
				"branch": branch,
				"area":   area,
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": maxSearchHits, "description": fmt.Sprintf("Most hits to return, default %d.", defaultSearchHits)},
			}, "query"),
			Call: s.searchDocs,
		},
	}
}

func objectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

type toolArgs struct {
	Branch string `json:"branch"`
	Area   string `json:"area"`
	Path   string `json:"path"`
	Query  string `json:"query"`
	Limit  int    `json:"limit"`
}

func parseArgs(raw json.RawMessage) (toolArgs, error) {
	var a toolArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, errors.New("invalid arguments")
	}
	return a, nil
}

// openedAreas are the areas of one branch a tool reads, open until close is called.
type openedAreas struct {
	slug  string
	areas []markdown.Area
	// leftOut says the caller asked for all areas but may not read the private one.
	leftOut bool
}

func (o openedAreas) close() {
	for _, a := range o.areas {
		a.Root.Close()
	}
}

// openAreas opens the areas a tool call asks for and its caller may read.
func (s *server) openAreas(r *http.Request, branch, area string) (openedAreas, error) {
	slug := branch
	if slug == "" {
		slug = s.cfg.DefaultBranch
	}
	if !config.SlugPattern.MatchString(slug) {
		return openedAreas{}, fmt.Errorf("%q is not a branch name as docs addresses use it (lowercase letters, digits, -)", slug)
	}
	readable := s.readableAreas(r)
	var wanted []string
	leftOut := false
	switch area {
	case "", site.Public:
		wanted = []string{site.Public}
	case site.Private:
		if !slices.Contains(readable, site.Private) {
			return openedAreas{}, errPrivateNeedsSignIn
		}
		wanted = []string{site.Private}
	case areaAll:
		wanted = readable
		leftOut = !slices.Contains(readable, site.Private)
	default:
		return openedAreas{}, fmt.Errorf("unknown area %q; use public, private or all", area)
	}

	opened := openedAreas{slug: slug, leftOut: leftOut}
	for _, name := range wanted {
		root, err := s.sites.Area(slug, name)
		if errors.Is(err, site.ErrNotFound) {
			continue
		}
		if err != nil {
			opened.close()
			s.log.Error("open area", "slug", slug, "area", name, "error", err.Error())
			return openedAreas{}, fmt.Errorf("could not open the docs of branch %s", slug)
		}
		opened.areas = append(opened.areas, markdown.Area{Name: name, Root: root})
	}
	if len(opened.areas) == 0 {
		return openedAreas{}, fmt.Errorf("branch %s has no docs in this area", slug)
	}
	return opened, nil
}

func (o openedAreas) heading() string {
	names := make([]string, len(o.areas))
	for i, a := range o.areas {
		names[i] = a.Name
	}
	return fmt.Sprintf("branch %s, area %s", o.slug, strings.Join(names, " and "))
}

func (o openedAreas) note() string {
	if o.leftOut {
		return "\n\nOnly the public area is included: the private area needs sign-in."
	}
	return ""
}

func (s *server) logTool(tool, slug, area string, hits int) {
	if area == "" {
		area = site.Public
	}
	s.log.Info("mcp tool", "tool", tool, "branch", slug, "area", area, "hits", hits)
}

func (s *server) listPages(r *http.Request, raw json.RawMessage) (string, error) {
	a, err := parseArgs(raw)
	if err != nil {
		return "", err
	}
	opened, err := s.openAreas(r, a.Branch, a.Area)
	if err != nil {
		return "", err
	}
	defer opened.close()
	pages, incomplete, err := markdown.Pages(opened.areas)
	if err != nil {
		return "", s.toolError("list_pages", err)
	}
	s.logTool("list_pages", opened.slug, a.Area, len(pages))

	var b strings.Builder
	fmt.Fprintf(&b, "%d pages, %s:\n", len(pages), opened.heading())
	for _, p := range pages {
		fmt.Fprintf(&b, "\n- %s: %s", p.Path, p.Title)
	}
	if incomplete {
		fmt.Fprintf(&b, "\n\nThe list stops after %d pages; use search_docs to find the others.", markdown.MaxSearchFiles)
	}
	b.WriteString(opened.note())
	return b.String(), nil
}

func (s *server) readPage(r *http.Request, raw json.RawMessage) (string, error) {
	a, err := parseArgs(raw)
	if err != nil {
		return "", err
	}
	ref, err := markdown.ParseRef(a.Path)
	if err != nil {
		return "", err
	}
	// A link from llms.txt names its branch; a branch given as well must be the same.
	branch := a.Branch
	if ref.Branch != "" {
		if branch != "" && branch != ref.Branch {
			return "", fmt.Errorf("the path belongs to branch %s, not %s", ref.Branch, branch)
		}
		branch = ref.Branch
	}
	opened, err := s.openAreas(r, branch, ref.Area)
	if err != nil {
		return "", err
	}
	defer opened.close()
	doc, err := markdown.Read(opened.areas[0], ref)
	if err != nil {
		s.logTool("read_page", opened.slug, ref.Area, 0)
		return "", s.toolError("read_page", err)
	}
	s.logTool("read_page", opened.slug, ref.Area, 1)

	text := fmt.Sprintf("Page %s (branch %s)\n\n%s", doc.Path, opened.slug, doc.Content)
	if doc.Truncated {
		text += fmt.Sprintf("\n\n[The page is longer than %d KB and was cut here.]", markdown.MaxPageBytes>>10)
	}
	return text, nil
}

// toolError logs errors that point to a fault of the server, not of the request, and returns
// err for the model.
func (s *server) toolError(tool string, err error) error {
	if !errors.Is(err, markdown.ErrNoMarkdown) && !errors.Is(err, markdown.ErrPageNotFound) {
		s.log.Error("mcp tool", "tool", tool, "error", err.Error())
	}
	return err
}

func (s *server) searchDocs(r *http.Request, raw json.RawMessage) (string, error) {
	a, err := parseArgs(raw)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Query) == "" {
		return "", errors.New("query is empty")
	}
	limit := a.Limit
	if limit <= 0 {
		limit = defaultSearchHits
	}
	limit = min(limit, maxSearchHits)
	opened, err := s.openAreas(r, a.Branch, a.Area)
	if err != nil {
		return "", err
	}
	defer opened.close()
	result, err := markdown.Search(opened.areas, a.Query, limit)
	if err != nil {
		return "", s.toolError("search_docs", err)
	}
	s.logTool("search_docs", opened.slug, a.Area, len(result.Hits))

	var b strings.Builder
	fmt.Fprintf(&b, "%d hits, %s:\n", len(result.Hits), opened.heading())
	for i, h := range result.Hits {
		fmt.Fprintf(&b, "\n%d. %s: %s\n   %s", i+1, h.Path, h.Title, h.Snippet)
	}
	if result.Incomplete {
		b.WriteString("\n\nThe search stopped at its read limit before it looked at every page.")
	}
	b.WriteString(opened.note())
	return b.String(), nil
}

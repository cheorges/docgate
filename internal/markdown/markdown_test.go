package markdown_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cheorges/docgate/internal/markdown"
)

// writeArea creates an area folder with the given files and returns it opened as markdown.Area.
func writeArea(t *testing.T, name string, files map[string]string) markdown.Area {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return markdown.Area{Name: name, Root: root}
}

const gettingStarted = `---
url: /main/public/guide/getting-started.md
---
# Getting started

You need a server with Docker. The deploy token must be at least 32 characters.

## Start docgate

Run the container.
`

const escalation = `---
url: /main/private/clinic/escalation.md
---
# Escalation

A NEWS2 score of 7 calls the doctor on duty at once.
`

func publicArea(t *testing.T) markdown.Area {
	return writeArea(t, "public", map[string]string{
		"guide/getting-started.md":   gettingStarted,
		"guide/getting-started.html": "<html>not markdown</html>",
		"guide/configuration.md":     "# Configuration\n\nSet PUBLIC_URL. The token goes into DEPLOY_TOKEN.\n",
		"index.md":                   "No heading here, just text about docgate.\n",
		"llms.txt":                   "# docgate\n",
	})
}

func privateArea(t *testing.T) markdown.Area {
	return writeArea(t, "private", map[string]string{"clinic/escalation.md": escalation})
}

func TestPagesListsMarkdownWithAreaAndTitle(t *testing.T) {
	pages, incomplete, err := markdown.Pages([]markdown.Area{publicArea(t), privateArea(t)})
	if err != nil || incomplete {
		t.Fatalf("Pages: %v", err)
	}
	want := []markdown.Page{
		{Path: "public/guide/configuration", Title: "Configuration"},
		{Path: "public/guide/getting-started", Title: "Getting started"},
		{Path: "public/index", Title: "public/index"},
		{Path: "private/clinic/escalation", Title: "Escalation"},
	}
	if len(pages) != len(want) {
		t.Fatalf("pages = %+v, want %+v", pages, want)
	}
	for i := range want {
		if pages[i] != want[i] {
			t.Errorf("pages[%d] = %+v, want %+v", i, pages[i], want[i])
		}
	}
}

func TestPagesWithoutMarkdownSaysSo(t *testing.T) {
	area := writeArea(t, "public", map[string]string{"index.html": "<html></html>"})
	_, _, err := markdown.Pages([]markdown.Area{area})
	if !errors.Is(err, markdown.ErrNoMarkdown) {
		t.Fatalf("err = %v, want ErrNoMarkdown", err)
	}
}

func TestParseRefAcceptsEveryPathForm(t *testing.T) {
	tests := []struct {
		ref  string
		want markdown.Ref
	}{
		{"public/guide/getting-started", markdown.Ref{Area: "public", Name: "guide/getting-started.md"}},
		{"public/guide/getting-started.md", markdown.Ref{Area: "public", Name: "guide/getting-started.md"}},
		{"/main/public/guide/getting-started.md", markdown.Ref{Branch: "main", Area: "public", Name: "guide/getting-started.md"}},
		{"main/public/guide/getting-started.md", markdown.Ref{Branch: "main", Area: "public", Name: "guide/getting-started.md"}},
		{"private/clinic/escalation", markdown.Ref{Area: "private", Name: "clinic/escalation.md"}},
		{"public/team/private/notes", markdown.Ref{Area: "public", Name: "team/private/notes.md"}},
		{"/main/public/team/private/notes.md", markdown.Ref{Branch: "main", Area: "public", Name: "team/private/notes.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			got, err := markdown.ParseRef(tt.ref)
			if err != nil || got != tt.want {
				t.Fatalf("ParseRef = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestParseRefRefusesPathsOutsideAnArea(t *testing.T) {
	for _, ref := range []string{
		"public/../private/clinic/escalation",
		"public/guide/../../private/clinic/escalation.md",
		"guide/getting-started",
		"public",
		"",
	} {
		t.Run(ref, func(t *testing.T) {
			if _, err := markdown.ParseRef(ref); !errors.Is(err, markdown.ErrPageNotFound) {
				t.Fatalf("err = %v, want ErrPageNotFound", err)
			}
		})
	}
}

func read(t *testing.T, area markdown.Area, ref string) (markdown.Document, error) {
	t.Helper()
	r, err := markdown.ParseRef(ref)
	if err != nil {
		return markdown.Document{}, err
	}
	return markdown.Read(area, r)
}

func TestReadReturnsThePageWithoutFrontMatter(t *testing.T) {
	page, err := read(t, publicArea(t), "public/guide/getting-started")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if page.Path != "public/guide/getting-started" || page.Title != "Getting started" {
		t.Errorf("page = %+v", page)
	}
	if !strings.Contains(page.Content, "at least 32 characters") || strings.Contains(page.Content, "url:") || page.Truncated {
		t.Errorf("content = %q, truncated = %v", page.Content, page.Truncated)
	}
}

func TestReadRefusesWhatIsNotAPageOfTheArea(t *testing.T) {
	area := publicArea(t)
	for _, ref := range []string{
		"public/guide/getting-started.html",
		"private/clinic/escalation",
		"public/guide%2F..%2F..%2Fprivate/clinic/escalation",
		"public/llms.txt",
		"public/missing",
	} {
		t.Run(ref, func(t *testing.T) {
			if _, err := read(t, area, ref); !errors.Is(err, markdown.ErrPageNotFound) {
				t.Fatalf("err = %v, want ErrPageNotFound", err)
			}
		})
	}
}

func TestReadInAnAreaWithoutMarkdownSaysSo(t *testing.T) {
	area := writeArea(t, "public", map[string]string{"index.html": "<html></html>"})
	if _, err := read(t, area, "public/index"); !errors.Is(err, markdown.ErrNoMarkdown) {
		t.Fatalf("err = %v, want ErrNoMarkdown", err)
	}
}

func TestReadTruncatesLargePages(t *testing.T) {
	big := "# Big\n\n" + strings.Repeat("word ", markdown.MaxPageBytes)
	page, err := read(t, writeArea(t, "public", map[string]string{"big.md": big}), "public/big")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !page.Truncated || len(page.Content) > markdown.MaxPageBytes {
		t.Errorf("truncated = %v, len = %d", page.Truncated, len(page.Content))
	}
}

func TestPagesStopsAtTheFileLimit(t *testing.T) {
	files := map[string]string{}
	for i := range markdown.MaxSearchFiles + 3 {
		files[fmt.Sprintf("p/%04d.md", i)] = "# page\n"
	}
	pages, incomplete, err := markdown.Pages([]markdown.Area{writeArea(t, "public", files)})
	if err != nil {
		t.Fatalf("Pages: %v", err)
	}
	if !incomplete || len(pages) != markdown.MaxSearchFiles {
		t.Fatalf("pages = %d, incomplete = %v", len(pages), incomplete)
	}
}

func TestSearchSnippetFollowsTheMatchWhenLowercasingChangesLengths(t *testing.T) {
	// The Kelvin sign is three bytes, its lowercase k one; each would shift a position taken
	// from the lowercased text by two bytes.
	body := "# Units\n\n" + strings.Repeat("\u212a ", 300) + "needle here\n"
	result, err := markdown.Search([]markdown.Area{writeArea(t, "public", map[string]string{"u.md": body})}, "needle", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Hits) != 1 || !strings.Contains(result.Hits[0].Snippet, "needle") {
		t.Fatalf("hits = %+v, want a snippet with the match", result.Hits)
	}
}

func TestSearchRanksTitleAndHeadingsHigher(t *testing.T) {
	areas := []markdown.Area{publicArea(t), privateArea(t)}

	result, err := markdown.Search(areas, "Token", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Hits) != 2 {
		t.Fatalf("hits = %+v, want two pages that mention token", result.Hits)
	}
	if result.Hits[0].Path != "public/guide/configuration" && result.Hits[0].Path != "public/guide/getting-started" {
		t.Errorf("first hit = %+v", result.Hits[0])
	}

	result, err = markdown.Search(areas, "escalation news2", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Hits) != 1 || result.Hits[0].Path != "private/clinic/escalation" {
		t.Fatalf("hits = %+v", result.Hits)
	}
	if !strings.Contains(result.Hits[0].Snippet, "NEWS2 score of 7") {
		t.Errorf("snippet = %q", result.Hits[0].Snippet)
	}
	if strings.Contains(result.Hits[0].Snippet, "url:") {
		t.Errorf("snippet shows the front matter: %q", result.Hits[0].Snippet)
	}
}

func TestSearchPrefersPagesWithTheTermInAHeading(t *testing.T) {
	area := writeArea(t, "public", map[string]string{
		"a.md": "# Other\n\nstart start\n",
		"b.md": "# Start\n\nstart\n",
	})
	result, err := markdown.Search([]markdown.Area{area}, "start", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Hits) != 2 || result.Hits[0].Path != "public/b" {
		t.Fatalf("hits = %+v, want public/b first", result.Hits)
	}
}

func TestSearchHonoursTheLimit(t *testing.T) {
	files := map[string]string{}
	for _, name := range []string{"a", "b", "c", "d"} {
		files[name+".md"] = "# " + name + "\n\ntoken\n"
	}
	result, err := markdown.Search([]markdown.Area{writeArea(t, "public", files)}, "token", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Hits) != 3 {
		t.Fatalf("hits = %d, want 3", len(result.Hits))
	}
}

func TestSearchStopsAtTheReadLimit(t *testing.T) {
	files := map[string]string{}
	for i := range markdown.MaxSearchFiles + 5 {
		files[filepath.Join("p", strings.Repeat("x", 1+i%7), string(rune('a'+i%26))+strings.Repeat("y", i/26)+".md")] = "token\n"
	}
	result, err := markdown.Search([]markdown.Area{writeArea(t, "public", files)}, "token", 25)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !result.Incomplete {
		t.Fatal("Incomplete = false, want true after the file limit")
	}
}

func TestSearchWithoutMarkdownSaysSo(t *testing.T) {
	area := writeArea(t, "public", map[string]string{"index.html": "<html></html>"})
	_, err := markdown.Search([]markdown.Area{area}, "token", 10)
	if !errors.Is(err, markdown.ErrNoMarkdown) {
		t.Fatalf("err = %v, want ErrNoMarkdown", err)
	}
}

func TestTitleOfSiteReadsLlmsTxt(t *testing.T) {
	if got := markdown.SiteTitle(publicArea(t)); got != "docgate" {
		t.Errorf("SiteTitle = %q, want docgate", got)
	}
	empty := writeArea(t, "public", map[string]string{"index.md": "# x\n"})
	if got := markdown.SiteTitle(empty); got != "" {
		t.Errorf("SiteTitle without llms.txt = %q, want empty", got)
	}
}

// Package markdown reads the Markdown copies of a site's pages, which vitepress-plugin-llms writes
// next to the HTML, so AI tools can list, read and search a branch's documentation.
package markdown

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on how much one call reads.
const (
	// MaxPageBytes is the most of a page Read returns; longer pages are cut.
	MaxPageBytes = 200 << 10
	// MaxSearchFiles and MaxSearchBytes bound one search over all its areas.
	MaxSearchFiles = 2000
	MaxSearchBytes = 20 << 20
)

const (
	markdownExt   = ".md"
	snippetLength = 200
	titleBytes    = 8 << 10
)

var (
	// ErrNoMarkdown means the areas hold no Markdown pages: the build lacks vitepress-plugin-llms.
	ErrNoMarkdown = errors.New("no Markdown pages in this branch; build the docs with vitepress-plugin-llms")
	// ErrPageNotFound means the path names no Markdown page in the areas the caller may read.
	ErrPageNotFound = errors.New("page not found")
)

// Area is one readable area of a branch, such as "public", with the root its files lie in.
type Area struct {
	Name string
	Root *os.Root
}

// Page names one page: its path as "<area>/<path without .md>" and its title.
type Page struct {
	Path  string
	Title string
}

// Document is a page with its Markdown, without the front matter.
type Document struct {
	Path      string
	Title     string
	Content   string
	Truncated bool
}

// Hit is one page a search found, with a piece of text around the first match.
type Hit struct {
	Path    string
	Title   string
	Snippet string
}

// SearchResult holds the hits, best first. Incomplete says the search stopped at a read limit
// before it had looked at every page.
type SearchResult struct {
	Hits       []Hit
	Incomplete bool
}

// Pages lists the Markdown pages of the areas, area by area, sorted by path. Like a search, it
// stops after MaxSearchFiles pages and then reports itself incomplete.
func Pages(areas []Area) (pages []Page, incomplete bool, err error) {
	for _, area := range areas {
		names, err := markdownFiles(area)
		if err != nil {
			return nil, false, err
		}
		for _, name := range names {
			if len(pages) == MaxSearchFiles {
				return pages, true, nil
			}
			// The title is the first heading, which sits near the top of the page.
			text, _, err := readFile(area.Root, name, titleBytes)
			if err != nil {
				return nil, false, err
			}
			p := pagePath(area.Name, name)
			pages = append(pages, Page{Path: p, Title: title(stripFrontMatter(text), p)})
		}
	}
	if len(pages) == 0 {
		return nil, false, ErrNoMarkdown
	}
	return pages, false, nil
}

// Ref is a parsed page reference: the area, the file name inside it, and the branch if the
// reference names one.
type Ref struct {
	Branch string
	Area   string
	Name   string
}

// ParseRef parses a page reference: "<area>/<path>", with or without ".md", or the form
// llms.txt links use, "/<branch>/<area>/<path>.md", also without the leading slash.
func ParseRef(ref string) (Ref, error) {
	llmsForm := strings.HasPrefix(ref, "/")
	parts := strings.Split(strings.TrimPrefix(ref, "/"), "/")
	var r Ref
	if llmsForm || (len(parts) > 2 && !isAreaName(parts[0]) && isAreaName(parts[1])) {
		r.Branch = parts[0]
		parts = parts[1:]
	}
	if len(parts) < 2 || !isAreaName(parts[0]) {
		return Ref{}, ErrPageNotFound
	}
	r.Area = parts[0]
	r.Name = strings.TrimSuffix(strings.Join(parts[1:], "/"), markdownExt) + markdownExt
	if !fs.ValidPath(r.Name) || strings.ContainsRune(r.Name, '\\') {
		return Ref{}, ErrPageNotFound
	}
	return r, nil
}

// Read returns the page ref names from area, which must be the area the reference names.
func Read(area Area, ref Ref) (Document, error) {
	if area.Name != ref.Area {
		return Document{}, ErrPageNotFound
	}
	text, truncated, err := readFile(area.Root, ref.Name, MaxPageBytes)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errNotAFile) {
		if names, err := markdownFiles(area); err == nil && len(names) == 0 {
			return Document{}, ErrNoMarkdown
		}
		return Document{}, ErrPageNotFound
	}
	if err != nil {
		return Document{}, err
	}
	body := stripFrontMatter(text)
	p := pagePath(ref.Area, ref.Name)
	return Document{Path: p, Title: title(body, p), Content: body, Truncated: truncated}, nil
}

func isAreaName(s string) bool { return s == "public" || s == "private" }

// Search finds pages that contain any word of query, ranked by how often the words occur;
// occurrences in headings count twice. It returns at most limit hits.
func Search(areas []Area, query string, limit int) (SearchResult, error) {
	terms := uniqueTerms(query)
	type scored struct {
		hit   Hit
		score int
	}
	var (
		found      []scored
		files      int
		readBytes  int
		incomplete bool
	)
search:
	for _, area := range areas {
		names, err := markdownFiles(area)
		if err != nil {
			return SearchResult{}, err
		}
		for _, name := range names {
			if files == MaxSearchFiles || readBytes >= MaxSearchBytes {
				incomplete = true
				break search
			}
			files++
			text, truncated, err := readFile(area.Root, name, MaxSearchBytes-readBytes)
			if err != nil {
				return SearchResult{}, err
			}
			readBytes += len(text)
			if truncated {
				incomplete = true
			}
			body := stripFrontMatter(text)
			score, first := rank(body, terms)
			if score == 0 {
				continue
			}
			p := pagePath(area.Name, name)
			found = append(found, scored{Hit{Path: p, Title: title(body, p), Snippet: snippet(body, first)}, score})
		}
	}
	if files == 0 {
		return SearchResult{}, ErrNoMarkdown
	}
	slices.SortStableFunc(found, func(a, b scored) int { return b.score - a.score })
	result := SearchResult{Incomplete: incomplete}
	for _, f := range found[:min(limit, len(found))] {
		result.Hits = append(result.Hits, f.hit)
	}
	return result, nil
}

// rank counts the occurrences of terms in body, those in heading lines twice, and returns the
// byte position in body of the earliest match, or -1.
func rank(body string, terms []string) (score, first int) {
	lower, offsets := lowerWithOffsets(body)
	first = -1
	for _, term := range terms {
		n := strings.Count(lower, term)
		if n == 0 {
			continue
		}
		score += n
		if i := offsets[strings.Index(lower, term)]; first < 0 || i < first {
			first = i
		}
	}
	if score == 0 {
		return 0, -1
	}
	for line := range strings.Lines(lower) {
		if strings.HasPrefix(line, "#") {
			for _, term := range terms {
				score += strings.Count(line, term)
			}
		}
	}
	return score, first
}

// lowerWithOffsets lowercases s rune by rune and returns, for every byte of the result, the
// position of the rune in s it came from. Lowercasing can change a rune's length in bytes, so
// a position in the lowercased text is not a position in s.
func lowerWithOffsets(s string) (string, []int) {
	var b strings.Builder
	offsets := make([]int, 0, len(s))
	for i, r := range s {
		before := b.Len()
		b.WriteRune(unicode.ToLower(r))
		for range b.Len() - before {
			offsets = append(offsets, i)
		}
	}
	return b.String(), offsets
}

func uniqueTerms(query string) []string {
	var terms []string
	for _, f := range strings.Fields(strings.ToLower(query)) {
		if !slices.Contains(terms, f) {
			terms = append(terms, f)
		}
	}
	return terms
}

// snippet returns about snippetLength characters of body around position at, on one line.
func snippet(body string, at int) string {
	start := max(0, at-snippetLength/2)
	end := min(len(body), start+snippetLength)
	for start > 0 && !utf8.RuneStart(body[start]) {
		start--
	}
	for end < len(body) && !utf8.RuneStart(body[end]) {
		end++
	}
	s := strings.Join(strings.Fields(body[start:end]), " ")
	if start > 0 {
		s = "..." + s
	}
	if end < len(body) {
		s += "..."
	}
	return s
}

// SiteTitle returns the first heading of the area's llms.txt, or "" without one.
func SiteTitle(area Area) string {
	text, _, err := readFile(area.Root, "llms.txt", 64<<10)
	if err != nil {
		return ""
	}
	return title(text, "")
}

// markdownFiles lists the .md files of an area in lexical order.
func markdownFiles(area Area) ([]string, error) {
	var names []string
	err := fs.WalkDir(area.Root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && strings.HasSuffix(name, markdownExt) {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list pages of %s: %w", area.Name, err)
	}
	return names, nil
}

var errNotAFile = errors.New("not a regular file")

// readFile reads at most limit bytes of a regular file and says whether there was more.
func readFile(root *os.Root, name string, limit int) (text string, truncated bool, err error) {
	f, err := root.Open(name)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	if !info.Mode().IsRegular() {
		return "", false, errNotAFile
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", false, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) <= limit {
		return string(data), false, nil
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(data[cut]) {
		cut--
	}
	return string(data[:cut]), true, nil
}

func pagePath(area, name string) string {
	return path.Join(area, strings.TrimSuffix(name, markdownExt))
}

// stripFrontMatter removes a leading "---" block, as vitepress-plugin-llms writes one with the
// page's address.
func stripFrontMatter(text string) string {
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return text
	}
	_, after, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return text
	}
	return strings.TrimLeft(after, "\n")
}

// title returns the first level-one heading of text, or fallback.
func title(text, fallback string) string {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		if t, ok := strings.CutPrefix(sc.Text(), "# "); ok {
			return strings.TrimSpace(t)
		}
	}
	return fallback
}

package server_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/config"
)

type entry struct {
	name     string
	typ      byte
	body     string
	linkname string
}

// rawArchive builds a tar.gz from entries exactly as given, including kinds a VitePress build
// never contains.
func rawArchive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o644, Linkname: e.linkname}
		if e.typ == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %s: %v", e.name, err)
		}
		if e.typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatalf("tar body %s: %v", e.name, err)
			}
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

// releasesOf counts the unpacked releases of slug in the data directory.
func releasesOf(t *testing.T, h *harness, slug string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(h.Config.DataDir, "releases"))
	if err != nil {
		t.Fatalf("read releases: %v", err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), slug+".") {
			n++
		}
	}
	return n
}

// randomText returns n characters that gzip cannot shrink, so the request body is as large as
// the content.
func randomText(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, (n+1)/2)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)[:n]
}

// withConfig starts a second docgate on the same data directory with changed settings, as an
// operator would by restarting with a new configuration.
func (h *harness) withConfig(t *testing.T, adjust func(*config.Config)) *harness {
	t.Helper()
	dataDir := h.Config.DataDir
	return newHarness(t, func(c *config.Config) {
		c.DataDir = dataDir
		adjust(c)
	})
}

// putAsync uploads from another goroutine and returns the status, or 0 if the request failed.
func (h *harness) putAsync(t *testing.T, slug string, body io.Reader) int {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, h.URL+"/_api/v1/sites/"+slug, body)
	if err != nil {
		return 0
	}
	req.Header.Set("Authorization", "Bearer "+h.Config.DeployToken)
	resp, err := h.Client.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

// waitFor polls cond until it holds, failing the test after two seconds.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 2s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func file(name, body string) entry { return entry{name: name, typ: tar.TypeReg, body: body} }

// treeOutside lists every path below the data directory's parent that is not inside the data
// directory, to prove an upload wrote nothing outside.
func treeOutside(t *testing.T, dataDir string) []string {
	t.Helper()
	var paths []string
	parent := filepath.Dir(dataDir)
	err := filepath.WalkDir(parent, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dataDir {
			return filepath.SkipDir
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	return paths
}

func TestHostileArchivesAreRejected(t *testing.T) {
	cases := []struct {
		name    string
		entries []entry
	}{
		{"path with ..", []entry{file("public/../../evil.html", "x")}},
		{"absolute path", []entry{file("/etc/evil.html", "x")}},
		{"symbolic link", []entry{{name: "public/link", typ: tar.TypeSymlink, linkname: "/etc/passwd"}}},
		{"hard link", []entry{file("public/a", "x"), {name: "public/b", typ: tar.TypeLink, linkname: "public/a"}}},
		{"character device", []entry{{name: "public/dev", typ: tar.TypeChar}}},
		{"fifo", []entry{{name: "public/fifo", typ: tar.TypeFifo}}},
		{"unknown top folder", []entry{file("public/index.html", "x"), file("assets/app.js", "x")}},
		{"file at top level", []entry{file("index.html", "x")}},
		{"duplicate entry", []entry{file("public/index.html", "a"), file("public/index.html", "b")}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.upload(t, "main", sampleBuild)
			outsideBefore := treeOutside(t, h.Config.DataDir)

			resp := h.put(t, "main", h.Config.DeployToken, bytes.NewReader(rawArchive(t, tt.entries...)))

			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
			h.wantPage(t, "/main/public/", "home")
			if after := treeOutside(t, h.Config.DataDir); len(after) != len(outsideBefore) {
				t.Fatalf("files appeared outside the data directory: %v", after)
			}
			if n := releasesOf(t, h, "main"); n != 1 {
				t.Fatalf("releases of main = %d, want 1 (the rejected one must be gone)", n)
			}
		})
	}
}

func TestUploadLimits(t *testing.T) {
	big := strings.Repeat("x", 600)
	tests := []struct {
		name   string
		adjust func(*config.Config)
		files  map[string]string
		want   int
	}{
		{
			name:   "body over MAX_UPLOAD_BYTES",
			adjust: func(c *config.Config) { c.MaxUploadBytes = 100 },
			files:  map[string]string{"public/index.html": randomText(t, 2000)},
			want:   http.StatusRequestEntityTooLarge,
		},
		{
			name:   "unpacked sum over MAX_EXTRACTED_BYTES",
			adjust: func(c *config.Config) { c.MaxExtractedBytes = 1000 },
			files:  map[string]string{"public/a.html": big, "public/b.html": big},
			want:   http.StatusBadRequest,
		},
		{
			name:   "more than MAX_FILES files",
			adjust: func(c *config.Config) { c.MaxFiles = 2 },
			files:  map[string]string{"public/a.html": "a", "public/b.html": "b", "public/c.html": "c"},
			want:   http.StatusBadRequest,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.upload(t, "main", map[string]string{"public/index.html": "home"})
			h2 := h.withConfig(t, tt.adjust)

			resp := h2.upload(t, "main", tt.files)

			if resp.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.want)
			}
			// The rest of a body over the limit is never read, so the connection cannot serve
			// another request.
			if tt.want == http.StatusRequestEntityTooLarge && !resp.Close {
				t.Fatal("413 without Connection: close")
			}
			h2.wantPage(t, "/main/public/", "home")
		})
	}
}

func TestFoldersCountTowardMaxFiles(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.MaxFiles = 3 })
	entries := []entry{file("public/index.html", "x")}
	for _, d := range []string{"public/a/", "public/b/", "public/c/"} {
		entries = append(entries, entry{name: d, typ: tar.TypeDir})
	}

	resp := h.put(t, "main", h.Config.DeployToken, bytes.NewReader(rawArchive(t, entries...)))

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestFoldersMadeForAFileCountTowardMaxFiles(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.MaxFiles = 10 })
	h.upload(t, "main", map[string]string{"public/index.html": "home"})
	h2 := h.withConfig(t, func(c *config.Config) { c.MaxFiles = 10 })

	// One file, twenty folders deep: the folders are not entries of their own.
	deep := "public/" + strings.Repeat("a/", 20) + "x.html"
	resp := h2.put(t, "main", h2.Config.DeployToken, bytes.NewReader(rawArchive(t, file(deep, "x"))))

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	h2.wantPage(t, "/main/public/", "home")
}

func TestLimitsAtTheBoundaryPass(t *testing.T) {
	h := newHarness(t, func(c *config.Config) {
		c.MaxExtractedBytes = 1200
		c.MaxFiles = 3 // the folder public/ and two files
	})
	big := strings.Repeat("x", 600)

	resp := h.upload(t, "main", map[string]string{"public/a.html": big, "public/b.html": big})

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
}

func TestMaxSitesStopsNewSlugsOnly(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.MaxSites = 2 })
	h.upload(t, "one", sampleBuild)
	h.upload(t, "two", sampleBuild)

	if resp := h.upload(t, "three", sampleBuild); resp.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("third slug: status = %d, want 507", resp.StatusCode)
	}
	h.wantStatus(t, "/three/public/", http.StatusNotFound)
	if resp := h.upload(t, "two", map[string]string{"public/index.html": "two v2"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("existing slug: status = %d, want 200", resp.StatusCode)
	}
	h.wantPage(t, "/two/public/", "two v2")
}

func TestPreviousReleaseIsKeptUntilTheNextUpload(t *testing.T) {
	h := newHarness(t)

	h.upload(t, "main", map[string]string{"public/index.html": "v1"})
	if n := releasesOf(t, h, "main"); n != 1 {
		t.Fatalf("after 1 upload: releases = %d, want 1", n)
	}
	h.upload(t, "main", map[string]string{"public/index.html": "v2"})
	if n := releasesOf(t, h, "main"); n != 2 {
		t.Fatalf("after 2 uploads: releases = %d, want 2", n)
	}
	h.upload(t, "main", map[string]string{"public/index.html": "v3"})
	if n := releasesOf(t, h, "main"); n != 2 {
		t.Fatalf("after 3 uploads: releases = %d, want 2", n)
	}
	h.wantPage(t, "/main/public/", "v3")
}

func TestReleasesOfSimilarSlugsStayApart(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "a-b", map[string]string{"public/index.html": "a-b"})
	for range 3 {
		h.upload(t, "a", map[string]string{"public/index.html": "a"})
	}

	h.wantPage(t, "/a-b/public/", "a-b")
}

func TestStartupRemovesLeftoversButKeepsThePreviousRelease(t *testing.T) {
	dataDir := t.TempDir()
	first := newHarness(t, func(c *config.Config) { c.DataDir = dataDir })
	first.upload(t, "main", map[string]string{"public/index.html": "v1"})
	first.Clock.Advance(time.Minute)
	first.upload(t, "main", map[string]string{"public/index.html": "v2"})
	leftovers := []string{
		"gone.20260101T000000.000000000Z.abcd", // a slug that no longer exists
		"main.19990101T000000.000000000Z.abcd", // older than the previous release
		"main.29991231T000000.000000000Z.abcd", // an upload that stopped half-way
	}
	for _, name := range leftovers {
		if err := os.MkdirAll(filepath.Join(dataDir, "releases", name, "public"), 0o750); err != nil {
			t.Fatal(err)
		}
	}

	second := newHarness(t, func(c *config.Config) { c.DataDir = dataDir })

	for _, name := range leftovers {
		if _, err := os.Stat(filepath.Join(dataDir, "releases", name)); !os.IsNotExist(err) {
			t.Errorf("leftover %s still there (err = %v)", name, err)
		}
	}
	if n := releasesOf(t, second, "main"); n != 2 {
		t.Fatalf("releases of main after restart = %d, want 2 (current and previous)", n)
	}
	second.wantPage(t, "/main/public/", "v2")
}

func TestBodyOverTheLimitAfterTheArchiveEndsIsRefused(t *testing.T) {
	data := archive(t, map[string]string{"public/index.html": "x"})
	h := newHarness(t, func(c *config.Config) { c.MaxUploadBytes = int64(len(data)) + 10 })

	padded := append(append([]byte{}, data...), make([]byte, 100)...)
	resp := h.put(t, "main", h.Config.DeployToken, bytes.NewReader(padded))

	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
}

func TestConcurrentUploadsToOneSlugRunOneAfterTheOther(t *testing.T) {
	h := newHarness(t)
	h.upload(t, "main", sampleBuild)

	slow := &slowBody{
		data:    archive(t, map[string]string{"public/index.html": "first"}),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(slow.release) }) }
	t.Cleanup(release)

	firstDone := make(chan int, 1)
	go func() { firstDone <- h.putAsync(t, "main", slow) }()
	<-slow.started
	// The server creates the release folder only once it holds the slug's lock.
	waitFor(t, func() bool { return releasesOf(t, h, "main") == 2 })

	secondDone := make(chan int, 1)
	go func() {
		secondDone <- h.putAsync(t, "main", bytes.NewReader(archive(t, map[string]string{"public/index.html": "second"})))
	}()

	select {
	case code := <-secondDone:
		t.Fatalf("second upload finished (status %d) while the first still held the slug", code)
	case <-time.After(200 * time.Millisecond):
	}

	release()
	if code := <-firstDone; code != http.StatusOK {
		t.Fatalf("first upload: status = %d, want 200", code)
	}
	if code := <-secondDone; code != http.StatusOK {
		t.Fatalf("second upload: status = %d, want 200", code)
	}
	h.wantPage(t, "/main/public/", "second")
	if n := releasesOf(t, h, "main"); n != 2 {
		t.Fatalf("releases = %d, want 2", n)
	}
}

// Package site keeps the uploaded builds of every branch on disk and switches between them
// without a moment in which a reader could see a half-written site.
//
// Layout below the data directory:
//
//	releases/<slug>.<time>.<random>/{public,private}/...   one unpacked upload each
//	sites/<slug> -> ../releases/<...>                       the release a slug serves now
package site

import (
	"archive/tar"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Areas are the top-level folders an upload may contain.
const (
	Public  = "public"
	Private = "private"
)

const (
	releasesDir = "releases"
	sitesDir    = "sites"
	tmpPrefix   = ".tmp-"
)

// ErrInvalidArchive is returned when an upload is not a usable tar.gz.
var ErrInvalidArchive = errors.New("invalid archive")

// ErrNotFound is returned when a slug or one of its areas does not exist.
var ErrNotFound = errors.New("not found")

// ErrNoRoom is returned when an upload for a new slug would exceed the number of sites.
var ErrNoRoom = errors.New("no room for this upload")

// Limits bound what uploads may use.
type Limits struct {
	MaxExtractedBytes int64
	MaxFiles          int
	MaxSites          int
}

// Store manages the sites below one data directory. Callers check slugs before passing them.
type Store struct {
	root   *os.Root
	now    func() time.Time
	limits Limits
	log    *slog.Logger

	mu        sync.Mutex             // guards slugLocks and the switch of new slugs
	slugLocks map[string]*sync.Mutex // one per slug, so uploads to it run one after the other
}

// Open prepares dir for use, removes what earlier runs left behind, and returns a Store on it.
func Open(dir string, now func() time.Time, limits Limits, log *slog.Logger) (*Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open data dir: %w", err)
	}
	for _, d := range []string{releasesDir, sitesDir} {
		if err := root.MkdirAll(d, 0o750); err != nil {
			return nil, fmt.Errorf("create %s: %w", d, err)
		}
	}
	s := &Store{root: root, now: now, limits: limits, log: log, slugLocks: map[string]*sync.Mutex{}}
	if err := s.removeLeftovers(); err != nil {
		return nil, err
	}
	return s, nil
}

// Put unpacks the tar.gz from r as the new release of slug and switches the slug to it.
// created reports whether the slug did not exist before. On error the slug keeps serving what
// it served before. Uploads to the same slug run one after the other.
func (s *Store) Put(slug string, r io.Reader) (created bool, err error) {
	lock := s.slugLock(slug)
	lock.Lock()
	defer lock.Unlock()

	link := path.Join(sitesDir, slug)
	previous, err := s.root.Readlink(link)
	created = errors.Is(err, fs.ErrNotExist)
	if err != nil && !created {
		return false, fmt.Errorf("read link of %s: %w", slug, err)
	}
	if created {
		if err := s.checkSiteCount(); err != nil {
			return false, err
		}
	}
	release, err := s.newReleaseName(slug)
	if err != nil {
		return false, err
	}
	releasePath := path.Join(releasesDir, release)
	if err := s.root.Mkdir(releasePath, 0o750); err != nil {
		return false, fmt.Errorf("create release: %w", err)
	}
	if err := s.unpack(releasePath, r); err != nil {
		return false, s.discard(releasePath, err)
	}

	if err := s.switchTo(slug, release, created); err != nil {
		return false, s.discard(releasePath, err)
	}

	// Keep the previous release, so pages already open in a browser still find their files;
	// everything older of this slug goes.
	keep := map[string]bool{release: true, path.Base(previous): true}
	if err := s.removeReleases(slug, keep); err != nil {
		// The new release is live; a leftover old one only costs space until the next upload.
		s.log.Warn("remove old releases", "slug", slug, "error", err.Error())
	}
	return created, nil
}

// switchTo points slug at release. A new link under a temporary name is renamed over the old
// one: rename is atomic, so every request resolves either the old or the new release. For a
// new slug the site count is checked again under the store lock, because two new slugs may
// arrive at once and only one may take the last free place.
func (s *Store) switchTo(slug, release string, created bool) error {
	if created {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.checkSiteCount(); err != nil {
			return err
		}
	}
	tmp := path.Join(sitesDir, tmpPrefix+release)
	if err := s.root.Symlink(path.Join("..", releasesDir, release), tmp); err != nil {
		return fmt.Errorf("link release: %w", err)
	}
	if err := s.root.Rename(tmp, path.Join(sitesDir, slug)); err != nil {
		if rmErr := s.root.Remove(tmp); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove temporary link: %w", rmErr))
		}
		return fmt.Errorf("switch release: %w", err)
	}
	return nil
}

// Delete removes slug's site and all its releases. Readers see the site disappear at once,
// because the link goes first.
func (s *Store) Delete(slug string) error {
	lock := s.slugLock(slug)
	lock.Lock()
	defer lock.Unlock()

	if err := s.root.Remove(path.Join(sitesDir, slug)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("remove link of %s: %w", slug, err)
	}
	if err := s.removeReleases(slug, nil); err != nil {
		// The site is gone already; leftovers are removed at the next start.
		s.log.Warn("remove releases of deleted site", "slug", slug, "error", err.Error())
	}
	return nil
}

// Site describes one slug with a site.
type Site struct {
	Slug       string
	UploadedAt time.Time
}

// List returns every site, sorted by slug, with the time of the upload it serves.
func (s *Store) List() ([]Site, error) {
	current, err := s.slugs()
	if err != nil {
		return nil, err
	}
	sites := make([]Site, 0, len(current))
	for slug, release := range current {
		at, err := releaseTime(release)
		if err != nil {
			// One odd name must not hide the other sites; the site is listed without a time.
			s.log.Warn("read release time", "slug", slug, "error", err.Error())
		}
		sites = append(sites, Site{Slug: slug, UploadedAt: at})
	}
	slices.SortFunc(sites, func(a, b Site) int { return strings.Compare(a.Slug, b.Slug) })
	return sites, nil
}

func (s *Store) slugLock(slug string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.slugLocks[slug]
	if !ok {
		l = &sync.Mutex{}
		s.slugLocks[slug] = l
	}
	return l
}

func (s *Store) checkSiteCount() error {
	slugs, err := s.slugs()
	if err != nil {
		return err
	}
	if len(slugs) >= s.limits.MaxSites {
		return fmt.Errorf("%w: already %d sites", ErrNoRoom, len(slugs))
	}
	return nil
}

// slugs maps every slug that has a site to the release it serves.
func (s *Store) slugs() (map[string]string, error) {
	entries, err := fs.ReadDir(s.root.FS(), sitesDir)
	if err != nil {
		return nil, fmt.Errorf("list sites: %w", err)
	}
	slugs := make(map[string]string, len(entries))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			continue
		}
		target, err := s.root.Readlink(path.Join(sitesDir, e.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted since the listing was read
		}
		if err != nil {
			return nil, fmt.Errorf("read link of %s: %w", e.Name(), err)
		}
		slugs[e.Name()] = path.Base(target)
	}
	return slugs, nil
}

// removeReleases deletes the releases of slug that are not in keep.
func (s *Store) removeReleases(slug string, keep map[string]bool) error {
	entries, err := fs.ReadDir(s.root.FS(), releasesDir)
	if err != nil {
		return fmt.Errorf("list releases: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if releaseSlug(e.Name()) != slug || keep[e.Name()] {
			continue
		}
		if err := s.root.RemoveAll(path.Join(releasesDir, e.Name())); err != nil {
			errs = append(errs, fmt.Errorf("remove release %s: %w", e.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// removeLeftovers deletes temporary links and the releases an earlier run left behind: those
// of slugs that no longer exist and those of uploads that stopped half-way. For every slug it
// keeps the release it serves and the one before, so pages opened before a restart still load
// their files.
func (s *Store) removeLeftovers() error {
	entries, err := fs.ReadDir(s.root.FS(), sitesDir)
	if err != nil {
		return fmt.Errorf("list sites: %w", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			if err := s.root.Remove(path.Join(sitesDir, e.Name())); err != nil {
				return fmt.Errorf("remove %s: %w", e.Name(), err)
			}
		}
	}
	current, err := s.slugs()
	if err != nil {
		return err
	}
	releases, err := fs.ReadDir(s.root.FS(), releasesDir)
	if err != nil {
		return fmt.Errorf("list releases: %w", err)
	}
	// ReadDir sorts by name, and names of one slug sort in upload order, so the last release
	// older than the current one is the previous one.
	previous := map[string]string{}
	for _, e := range releases {
		slug := releaseSlug(e.Name())
		if cur, ok := current[slug]; ok && e.Name() < cur {
			previous[slug] = e.Name()
		}
	}
	for _, e := range releases {
		slug := releaseSlug(e.Name())
		if e.Name() == current[slug] || e.Name() == previous[slug] {
			continue
		}
		if err := s.root.RemoveAll(path.Join(releasesDir, e.Name())); err != nil {
			return fmt.Errorf("remove release %s: %w", e.Name(), err)
		}
	}
	return nil
}

// discard removes an unpacked release after a failed upload and returns cause, joined with
// any error from the cleanup.
func (s *Store) discard(releasePath string, cause error) error {
	if err := s.root.RemoveAll(releasePath); err != nil {
		return errors.Join(cause, fmt.Errorf("remove release: %w", err))
	}
	return cause
}

// Area opens the given area of the release slug serves now. The returned root stays on that
// release for its whole life, even if an upload switches the slug meanwhile.
func (s *Store) Area(slug, area string) (*os.Root, error) {
	r, err := s.root.OpenRoot(path.Join(sitesDir, slug, area))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("open %s of %s: %w", area, slug, err)
	}
	return r, nil
}

func (s *Store) newReleaseName(slug string) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("release name: %w", err)
	}
	// "." cannot occur in a slug, so the slug part of a release name is never ambiguous. The
	// fixed-width time makes names of one slug sort in upload order.
	return fmt.Sprintf("%s.%s.%s", slug, s.now().UTC().Format(releaseTimeLayout), hex.EncodeToString(b[:])), nil
}

const releaseTimeLayout = "20060102T150405.000000000Z"

// releaseTime returns when a release was uploaded, from its name <slug>.<time>.<random>.
func releaseTime(release string) (time.Time, error) {
	_, rest, _ := strings.Cut(release, ".")
	i := strings.LastIndex(rest, ".")
	if i < 0 {
		return time.Time{}, fmt.Errorf("release name %q has no time", release)
	}
	t, err := time.Parse(releaseTimeLayout, rest[:i])
	if err != nil {
		return time.Time{}, fmt.Errorf("release name %q: %w", release, err)
	}
	return t, nil
}

// releaseSlug returns the slug a release name belongs to.
func releaseSlug(release string) string {
	slug, _, _ := strings.Cut(release, ".")
	return slug
}

// unpack writes the archive's regular files below dir. Anything that is not a plain file or
// folder, or whose path leaves dir, rejects the whole archive.
func (s *Store) unpack(dir string, r io.Reader) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("%w: not gzip: %w", ErrInvalidArchive, err)
	}
	defer gz.Close()

	target, err := s.root.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open release: %w", err)
	}
	defer target.Close()

	tr := tar.NewReader(gz)
	body := archiveReader{tr}
	count := entryCounter{limit: s.limits.MaxFiles, seen: map[string]bool{}}
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			// Read the rest of the body too, so a body over the size limit is refused even when
			// the archive ends before the limit.
			if _, err := io.Copy(io.Discard, r); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
		}
		name, err := entryName(hdr.Name)
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		if top, rest, _ := strings.Cut(name, "/"); (top != Public && top != Private) || (rest == "" && hdr.Typeflag != tar.TypeDir) {
			return fmt.Errorf("%w: %s is outside public/ and private/", ErrInvalidArchive, hdr.Name)
		}
		if err := count.add(name); err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg {
			total += hdr.Size
			if total > s.limits.MaxExtractedBytes {
				return fmt.Errorf("%w: more than %d bytes unpacked", ErrInvalidArchive, s.limits.MaxExtractedBytes)
			}
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := target.MkdirAll(name, 0o750); err != nil {
				return classify(fmt.Errorf("create %s: %w", name, err))
			}
		case tar.TypeReg:
			if err := writeFile(target, name, body); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: %s is not a regular file or folder", ErrInvalidArchive, hdr.Name)
		}
	}
}

// entryCounter counts every file and folder an archive creates against MaxFiles, including the
// parent folders a file entry needs and the archive does not list. Each is counted once and
// before it is created, so neither many folders nor one deep path can use up inodes.
type entryCounter struct {
	limit int
	n     int
	seen  map[string]bool
}

func (c *entryCounter) add(name string) error {
	for i := 0; i <= len(name); i++ {
		if i < len(name) && name[i] != '/' {
			continue
		}
		p := name[:i]
		if c.seen[p] {
			continue
		}
		c.seen[p] = true
		c.n++
		if c.n > c.limit {
			return fmt.Errorf("%w: more than %d files and folders", ErrInvalidArchive, c.limit)
		}
	}
	return nil
}

// entryName turns an archive path into a clean relative path, accepting a leading "./".
// It returns "" for the archive's own top folder.
func entryName(raw string) (string, error) {
	if raw == "" || strings.HasPrefix(raw, "/") || strings.Contains(raw, "\\") {
		return "", fmt.Errorf("%w: path %q", ErrInvalidArchive, raw)
	}
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: path %q leaves the archive", ErrInvalidArchive, raw)
		}
	}
	name := path.Clean(raw)
	if name == "." {
		return "", nil
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("%w: path %q", ErrInvalidArchive, raw)
	}
	return name, nil
}

func writeFile(target *os.Root, name string, r io.Reader) error {
	if dir := path.Dir(name); dir != "." {
		if err := target.MkdirAll(dir, 0o750); err != nil {
			return classify(fmt.Errorf("create %s: %w", dir, err))
		}
	}
	f, err := target.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return classify(fmt.Errorf("write %s: %w", name, err))
	}
	if _, err := io.Copy(f, r); err != nil {
		return errors.Join(classify(fmt.Errorf("write %s: %w", name, err)), f.Close())
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", name, err)
	}
	return nil
}

// archiveReader marks read errors as the archive's fault, so a truncated upload is told apart
// from a failing disk while a file is copied.
type archiveReader struct{ r io.Reader }

func (a archiveReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("%w: %w", ErrInvalidArchive, err)
	}
	return n, err
}

// classify marks errors caused by the archive's own content as ErrInvalidArchive: a path that
// already exists (a duplicate entry) or that runs through a file (a file "public" followed by
// "public/x"). Everything else, such as a full disk, stays a server error.
func classify(err error) error {
	if errors.Is(err, ErrInvalidArchive) {
		return err
	}
	if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTDIR) {
		return fmt.Errorf("%w: %w", ErrInvalidArchive, err)
	}
	return err
}

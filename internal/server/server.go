// Package server assembles docgate's HTTP handler.
package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cheorges/docgate/internal/config"
	"github.com/cheorges/docgate/internal/site"
)

// GitHubEndpoints are the base addresses docgate talks to for login. Tests point them at a
// stand-in server.
type GitHubEndpoints struct {
	// WebURL serves the OAuth authorize and token endpoints, normally https://github.com.
	WebURL string
	// APIURL serves the REST API, normally https://api.github.com.
	APIURL string
}

// Deps are the outside dependencies of the handler.
type Deps struct {
	Now    func() time.Time
	GitHub GitHubEndpoints
	// Log receives operational messages; nil means slog.Default().
	Log *slog.Logger
	// Build is what /_info shows about this build.
	Build BuildInfo
	// HTTPClient loads the descriptions of MCP clients; nil means a plain client. Tests point
	// it at a stand-in server.
	HTTPClient *http.Client
}

type server struct {
	cfg       config.Config
	sites     *site.Store
	log       *slog.Logger
	tokenHash [sha256.Size]byte
	build     BuildInfo
	mcpAuth   *mcpAuth
}

// New builds the complete docgate handler.
func New(cfg config.Config, deps Deps) (http.Handler, error) {
	h, _, err := newHandler(cfg, deps)
	return h, err
}

// routes registers handlers on a ServeMux and remembers their patterns, so a test can
// compare them with the API description.
type routes struct {
	mux      *http.ServeMux
	patterns []string
}

func (r *routes) handle(pattern string, h http.HandlerFunc) {
	r.mux.HandleFunc(pattern, h)
	r.patterns = append(r.patterns, pattern)
}

// newHandler builds the handler and returns the patterns it serves.
func newHandler(cfg config.Config, deps Deps) (http.Handler, []string, error) {
	log := deps.Log
	if log == nil {
		log = slog.Default()
	}
	sites, err := site.Open(cfg.DataDir, deps.Now, site.Limits{
		MaxExtractedBytes: cfg.MaxExtractedBytes,
		MaxFiles:          cfg.MaxFiles,
		MaxSites:          cfg.MaxSites,
	}, log)
	if err != nil {
		return nil, nil, fmt.Errorf("open sites: %w", err)
	}
	s := &server{cfg: cfg, sites: sites, log: log, tokenHash: sha256.Sum256([]byte(cfg.DeployToken)), build: deps.Build}

	r := &routes{mux: http.NewServeMux()}
	r.handle("GET /_health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.handle("GET /_info", s.info)
	r.handle("GET /{$}", s.redirectToDefault)
	r.handle("PUT /_api/v1/sites/{slug}", s.requireToken(s.putSite))
	r.handle("DELETE /_api/v1/sites/{slug}", s.requireToken(s.deleteSite))
	r.handle("GET /_api/v1/sites", s.requireToken(s.listSites))
	r.handle("GET /{slug}/public", s.redirectToArea(site.Public))
	r.handle("GET /{slug}/public/{path...}", s.servePublic)
	logins := newAuth(s, deps)
	logins.routes(r)
	s.mcpAuth = newMCPAuth(logins, deps)
	s.mcpAuth.routes(r)
	s.mcpRoutes(r)
	r.handle("GET /", notFound)
	return logRequests(log, securityHeaders(rejectDotSegments(r.mux))), r.patterns, nil
}

// logRequests writes one line per request with method, path, status and duration. The query
// string is left out everywhere: under /_auth/ it carries the OAuth code and state. Docker's
// healthchecks are logged only for debugging, so they do not drown the rest.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelInfo
		if r.URL.Path == "/_health" {
			level = slog.LevelDebug
		}
		log.Log(r.Context(), level, "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"bytes", rec.bytes,
			"duration_ms", float64(time.Since(start).Microseconds())/1000,
		)
	})
}

// statusRecorder remembers the status and size of an answer.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = status, true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	r.wroteHeader = true
	n, err := r.ResponseWriter.Write(p)
	r.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the underlying writer's fast path, which http.ServeContent uses for files.
func (r *statusRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.wroteHeader = true
	n, err := io.Copy(r.ResponseWriter, src)
	r.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// securityHeaders adds the headers every answer carries.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// rejectDotSegments answers 404 to any address with a "." or ".." segment, plain or encoded.
// Browsers resolve them before sending, so only a hand-made request has one, and Go's router
// would otherwise redirect it to the cleaned address, which can lie in another area or branch.
func rejectDotSegments(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for seg := range strings.SplitSeq(r.URL.Path, "/") {
			if seg == "." || seg == ".." {
				notFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// notFound answers an address nothing is served at with docgate's own 404 page.
func notFound(w http.ResponseWriter, _ *http.Request) {
	renderNotFound(w)
}

func (s *server) redirectToDefault(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/"+s.cfg.DefaultBranch+"/public/", http.StatusFound)
}

// redirectToArea sends /<slug>/<area> to the area's address with a trailing slash.
func (s *server) redirectToArea(area string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug, ok := slugFrom(r)
		if !ok {
			notFound(w, r)
			return
		}
		http.Redirect(w, r, "/"+slug+"/"+area+"/", http.StatusMovedPermanently)
	}
}

// slugFrom returns the request's slug and whether it is a valid one.
func slugFrom(r *http.Request) (string, bool) {
	slug := r.PathValue("slug")
	return slug, config.SlugPattern.MatchString(slug)
}

// requireToken lets a request through only with the deploy token as bearer token. Both sides
// are hashed first, so the comparison takes the same time whatever the token's length.
func (s *server) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		got := sha256.Sum256([]byte(token))
		if !ok || subtle.ConstantTimeCompare(got[:], s.tokenHash[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *server) putSite(w http.ResponseWriter, r *http.Request) {
	slug, ok := slugFrom(r)
	if !ok {
		s.log.Warn("upload", "slug", slug, "bytes", 0, "result", "rejected", "reason", "invalid slug")
		http.Error(w, "invalid slug", http.StatusBadRequest)
		return
	}
	body := &countingReader{r: http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes)}
	created, err := s.sites.Put(slug, body)
	logUpload := func(level slog.Level, result string, args ...any) {
		s.log.Log(r.Context(), level, "upload", append([]any{"slug", slug, "bytes", body.n, "result", result}, args...)...)
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		logUpload(slog.LevelWarn, "rejected", "reason", "body too large")
		// The rest of the body stays unread, so the connection cannot carry another request.
		// http.MaxBytesReader would say so itself, but the request log's writer hides that.
		w.Header().Set("Connection", "close")
		http.Error(w, fmt.Sprintf("upload larger than %d bytes", tooLarge.Limit), http.StatusRequestEntityTooLarge)
	case errors.Is(err, site.ErrNoRoom):
		logUpload(slog.LevelWarn, "rejected", "reason", err.Error())
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
	case errors.Is(err, site.ErrInvalidArchive):
		// The uploader gets the details; the log only the kind, since they name files of the
		// private area.
		logUpload(slog.LevelWarn, "rejected", "reason", site.ErrInvalidArchive.Error())
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		logUpload(slog.LevelError, "failed", "error", err.Error())
		http.Error(w, "upload failed", http.StatusInternalServerError)
	case created:
		logUpload(slog.LevelInfo, "created")
		w.WriteHeader(http.StatusCreated)
	default:
		logUpload(slog.LevelInfo, "replaced")
		w.WriteHeader(http.StatusOK)
	}
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (s *server) deleteSite(w http.ResponseWriter, r *http.Request) {
	slug, ok := slugFrom(r)
	if !ok {
		s.log.Warn("delete", "slug", slug, "result", "rejected", "reason", "invalid slug")
		http.Error(w, "invalid slug", http.StatusBadRequest)
		return
	}
	err := s.sites.Delete(slug)
	switch {
	case errors.Is(err, site.ErrNotFound):
		s.log.Info("delete", "slug", slug, "result", "not found")
		http.NotFound(w, r)
	case err != nil:
		s.log.Error("delete", "slug", slug, "result", "failed", "error", err.Error())
		http.Error(w, "delete failed", http.StatusInternalServerError)
	default:
		s.log.Info("delete", "slug", slug, "result", "deleted")
		w.WriteHeader(http.StatusNoContent)
	}
}

type siteJSON struct {
	Slug       string    `json:"slug"`
	UploadedAt time.Time `json:"uploaded_at"`
}

func (s *server) listSites(w http.ResponseWriter, _ *http.Request) {
	sites, err := s.sites.List()
	if err != nil {
		s.log.Error("list failed", "error", err.Error())
		http.Error(w, "list failed", http.StatusInternalServerError)
		return
	}
	out := struct {
		Sites []siteJSON `json:"sites"`
	}{Sites: make([]siteJSON, 0, len(sites))}
	for _, st := range sites {
		out.Sites = append(out.Sites, siteJSON{Slug: st.Slug, UploadedAt: st.UploadedAt})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		s.log.Warn("write site list", "error", err.Error())
	}
}

func (s *server) servePublic(w http.ResponseWriter, r *http.Request) {
	s.serveArea(w, r, site.Public)
}

// serveArea answers like VitePress with cleanUrls: the file itself, then <path>.html, then
// <path>/index.html. A folder's index is served only at the address with a trailing slash, so
// relative links in it resolve; without the slash the reader is redirected there. Folders are
// never listed.
func (s *server) serveArea(w http.ResponseWriter, r *http.Request, area string) {
	slug, ok := slugFrom(r)
	if !ok {
		notFound(w, r)
		return
	}
	root, err := s.sites.Area(slug, area)
	if err != nil {
		if !errors.Is(err, site.ErrNotFound) {
			s.log.Error("open area", "slug", slug, "area", area, "error", err.Error())
		}
		notFound(w, r)
		return
	}
	defer root.Close()

	raw := r.PathValue("path")
	name := strings.TrimPrefix(path.Clean("/"+raw), "/")
	if raw == "" || strings.HasSuffix(raw, "/") {
		if s.serveFile(w, r, root, area, path.Join(name, "index.html")) {
			return
		}
		s.areaNotFound(w, r, root, area)
		return
	}
	if s.serveFile(w, r, root, area, name) || s.serveFile(w, r, root, area, name+".html") {
		return
	}
	if s.isFile(root, path.Join(name, "index.html")) {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}
	s.areaNotFound(w, r, root, area)
}

// notFoundPage is the page VitePress builds for addresses it has no page for.
const notFoundPage = "404.html"

// areaNotFound answers 404 with the area's own 404.html, as VitePress builds one, or with
// docgate's page when the build has none.
func (s *server) areaNotFound(w http.ResponseWriter, r *http.Request, root *os.Root, area string) {
	f, info, ok := s.openFile(root, notFoundPage)
	if !ok {
		notFound(w, r)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Cache-Control", cacheControl(area, notFoundPage))
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusNotFound)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, f); err != nil {
		s.log.Warn("write 404 page", "area", area, "error", err.Error())
	}
}

// cacheControl says how long browsers may keep a file. A file VitePress named after its content
// never changes and is kept for a year; everything else is checked on each visit. Nothing from
// a private area may sit in a shared cache.
func cacheControl(area, name string) string {
	immutable := strings.HasPrefix(name, "assets/") && hasBuildHash(path.Base(name))
	switch {
	case area == site.Private && immutable:
		return "private, max-age=31536000, immutable"
	case area == site.Private:
		return "private, no-cache"
	case immutable:
		return "public, max-age=31536000, immutable"
	default:
		return "no-cache"
	}
}

// hasBuildHash reports whether a file name carries the content hash VitePress gives the files
// it builds: names follow [name].[hash].[ext], the hash being 8 characters of base64url, as in
// app.aRlosz3L.js or guide.md.Di2vIUpA.lean.js. Files a project keeps in its own public/assets/
// folder are copied without one and may change under the same name. To keep words and dates
// such as jquery.combined.js or report.20261213.pdf from passing for a hash, a hash must mix
// an upper-case letter with a lower-case letter or digit; the few real hashes without one are
// only revalidated, never served stale.
func hasBuildHash(name string) bool {
	parts := strings.Split(name, ".")
	if len(parts) < 3 {
		return false
	}
	for _, p := range parts[1 : len(parts)-1] {
		if looksLikeHash(p) {
			return true
		}
	}
	return false
}

func looksLikeHash(s string) bool {
	if len(s) != 8 {
		return false
	}
	var upper, other bool
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			other = true
		case c == '-' || c == '_':
		default:
			return false
		}
	}
	return upper && other
}

// serveFile writes the regular file name from root and reports whether there was one.
func (s *server) serveFile(w http.ResponseWriter, r *http.Request, root *os.Root, area, name string) bool {
	f, info, ok := s.openFile(root, name)
	if !ok {
		return false
	}
	defer f.Close()
	w.Header().Set("Cache-Control", cacheControl(area, name))
	// Every upload extracts afresh, so the time to the nanosecond tells releases apart where
	// Last-Modified, in whole seconds, cannot.
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

// openFile opens name from root if it is a regular file. The caller closes it.
func (s *server) openFile(root *os.Root, name string) (*os.File, os.FileInfo, bool) {
	f, err := root.Open(name)
	if err != nil {
		s.logUnexpected(name, err)
		return nil, nil, false
	}
	info, err := f.Stat()
	if err != nil {
		s.logUnexpected(name, err)
		f.Close()
		return nil, nil, false
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, false
	}
	return f, info, true
}

func (s *server) isFile(root *os.Root, name string) bool {
	info, err := root.Stat(name)
	if err != nil {
		s.logUnexpected(name, err)
		return false
	}
	return info.Mode().IsRegular()
}

// logUnexpected records errors other than a missing file: those are answered with 404 like a
// missing file, but an operator has to see them.
func (s *server) logUnexpected(name string, err error) {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return
	}
	s.log.Error("read site file", "file", name, "error", err.Error())
}

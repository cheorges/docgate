// Command docgate serves VitePress builds per branch, with a public area and a private area
// behind a GitHub login. Run it without arguments to serve, or with "healthcheck" to probe a
// running instance.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cheorges/docgate/internal/config"
	"github.com/cheorges/docgate/internal/server"
)

const (
	readHeaderTimeout  = 10 * time.Second
	shutdownTimeout    = 10 * time.Second
	healthcheckTimeout = 3 * time.Second
)

// Set by the release build with -ldflags "-X main.version=... -X main.commit=... -X main.buildDate=...".
var (
	version   = "dev"
	commit    string
	buildDate string
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout))
}

// run is the whole program: it returns the exit code and writes its logs to out.
func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) int {
	log := slog.New(slog.NewJSONHandler(out, nil))

	if len(args) > 0 && args[0] == "healthcheck" {
		return healthcheck(ctx, getenv, log)
	}
	if len(args) > 0 {
		log.Error("unknown command", "command", args[0])
		return 2
	}

	cfg, err := config.Load(getenv)
	if err != nil {
		log.Error("docgate cannot start", "error", err.Error())
		return 1
	}
	if err := serve(ctx, cfg, log); err != nil {
		log.Error("docgate stopped with an error", "error", err.Error())
		return 1
	}
	return 0
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	handler, err := server.New(cfg, server.Deps{
		Now:    time.Now,
		GitHub: server.GitHubEndpoints{WebURL: cfg.GitHubURL, APIURL: cfg.GitHubAPIURL},
		Log:    log,
		Build:  server.BuildInfo{Version: version, Commit: commit, Date: buildDate},
	})
	if err != nil {
		return fmt.Errorf("build handler: %w", err)
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.ListenAddr, err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: readHeaderTimeout}

	logStarted(log, cfg, ln.Addr().String())

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	log.Info("docgate stopped")
	return nil
}

// logStarted records the effective settings, so an operator sees the defaults that apply.
// Secrets are left out.
func logStarted(log *slog.Logger, cfg config.Config, addr string) {
	log.Info("docgate started",
		"addr", addr,
		"version", version,
		"public_url", cfg.PublicURL,
		"oauth_callback_url", cfg.OAuthCallbackURL,
		"github_url", cfg.GitHubURL,
		"default_branch", cfg.DefaultBranch,
		"data_dir", cfg.DataDir,
		"allowed_users", len(cfg.AllowedUsers),
		"session_ttl", cfg.SessionTTL.String(),
		"max_upload_bytes", cfg.MaxUploadBytes,
		"max_extracted_bytes", cfg.MaxExtractedBytes,
		"max_files", cfg.MaxFiles,
		"max_sites", cfg.MaxSites,
	)
}

// healthcheck asks the server next to it for /_health. It needs only LISTEN_ADDR, so it works
// in the container's HEALTHCHECK without the rest of the configuration.
func healthcheck(ctx context.Context, getenv func(string) string, log *slog.Logger) int {
	addr := getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		log.Error("healthcheck: invalid LISTEN_ADDR", "error", err.Error())
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}

	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()
	url := "http://" + net.JoinHostPort(host, port) + "/_health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Error("healthcheck: build request", "error", err.Error())
		return 1
	}
	client := &http.Client{Timeout: healthcheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		log.Error("healthcheck: no answer", "error", err.Error())
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Error("healthcheck: unhealthy", "status", resp.StatusCode)
		return 1
	}
	return 0
}

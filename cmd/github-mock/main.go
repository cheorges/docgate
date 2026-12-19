// Command github-mock stands in for GitHub's OAuth login in docgate's local demo. It offers two
// demo accounts: demo-reader, whom the demo lets into the private part, and demo-visitor, whom
// it refuses.
//
// Settings, from the environment: GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET and
// OAUTH_CALLBACK_URL, the same values docgate gets; MOCK_LISTEN_ADDR, default :8081.
package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/cheorges/docgate/internal/githubmock"
)

// Accounts of the demo. demo/compose.yaml lets the first into the private part.
var accounts = []githubmock.Account{
	{ID: 1001, Login: "demo-reader", Note: "allowed into the private part"},
	{ID: 2002, Login: "demo-visitor", Note: "not on the list of allowed accounts"},
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("github-mock stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	clientID, secret, callback := os.Getenv("GITHUB_CLIENT_ID"), os.Getenv("GITHUB_CLIENT_SECRET"), os.Getenv("OAUTH_CALLBACK_URL")
	if clientID == "" || secret == "" || callback == "" {
		return fmt.Errorf("set GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET and OAUTH_CALLBACK_URL")
	}
	addr := os.Getenv("MOCK_LISTEN_ADDR")
	if addr == "" {
		addr = ":8081"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           githubmock.New(clientID, secret, callback, accounts).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Info("github-mock started", "addr", addr, "callback", callback)
	return srv.ListenAndServe()
}

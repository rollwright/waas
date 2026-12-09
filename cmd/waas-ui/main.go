// Command waas-ui is the WaaS UI: pipelines record their deployments with
// it (waas metrics record), and it shows them. See docs/ui.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/rollwright/waas/internal/ui/app"
)

// Version is set at build time.
var Version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, err := parse(os.Args[1:], os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err == nil {
		err = app.Run(ctx, c, slog.New(slog.NewJSONHandler(os.Stderr, nil)), nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "waas-ui:", err)
		os.Exit(1)
	}
}

// parse reads the flags, each defaulting to its environment variable.
func parse(args []string, getenv func(string) string, out io.Writer) (app.Config, error) {
	c := app.Config{Version: Version}
	fs := flag.NewFlagSet("waas-ui", flag.ContinueOnError)
	fs.SetOutput(out)
	// Not WAAS_UI_PORT: Kubernetes sets that in every pod beside a Service
	// named waas-ui (WAAS_UI_PORT=tcp://…).
	port := getenv("WAAS_UI_SERVE_PORT")
	usage := "the port to serve on: 8080, :8080 or host:8080; default " + app.DefaultPort + " ($WAAS_UI_SERVE_PORT)"
	fs.StringVar(&c.Port, "port", port, usage)
	fs.StringVar(&c.Port, "p", port, usage+" (shorthand)")
	fs.StringVar(&c.DatabaseURL, "database-url", getenv("WAAS_UI_DATABASE_URL"),
		"the PostgreSQL database, postgres://...; without one, deployments are kept in memory and lost when the UI stops ($WAAS_UI_DATABASE_URL)")
	fs.StringVar(&c.KeysDir, "keys-dir", getenv("WAAS_UI_KEYS_DIR"),
		"a directory of API keys, one file per key named for it: a mounted Secret ($WAAS_UI_KEYS_DIR)")
	fs.StringVar(&c.OIDCConfig, "oidc-config", getenv("WAAS_UI_OIDC_CONFIG"),
		"a file of the OIDC issuers whose tokens are trusted ($WAAS_UI_OIDC_CONFIG)")
	fs.StringVar(&c.LoginConfig, "login-config", getenv("WAAS_UI_LOGIN_CONFIG"),
		"a file of the providers people sign in with to read, GitHub or OIDC; without one, reading is open ($WAAS_UI_LOGIN_CONFIG)")
	// A secret: from the environment only, never a flag.
	c.SessionKey = getenv("WAAS_UI_SESSION_KEY")
	version := fs.Bool("version", false, "print the version")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if *version {
		fmt.Fprintln(out, "waas-ui", Version)
		return c, flag.ErrHelp
	}
	return c, nil
}

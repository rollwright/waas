// Package app runs the WaaS UI: its configuration checked, the store and
// the authenticators made from it, and the server served until stopped.
package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rollwright/waas/internal/ui/auth"
	"github.com/rollwright/waas/internal/ui/login"
	"github.com/rollwright/waas/internal/ui/server"
	"github.com/rollwright/waas/internal/ui/store"
	"github.com/rollwright/waas/internal/ui/web"
)

// DefaultPort is where the UI serves when no port is given.
const DefaultPort = "8080"

// Config is how the UI runs.
type Config struct {
	// Port is where the UI serves: 8080, :8080 or host:8080; default
	// DefaultPort.
	Port string
	// DatabaseURL is the PostgreSQL database, postgres://...; empty keeps
	// deployments in memory, lost when the UI stops.
	DatabaseURL string
	// KeysDir is a directory of API keys (see auth.Keys).
	KeysDir string
	// OIDCConfig is a file of trusted OIDC issuers (see auth.OIDCConfig).
	OIDCConfig string
	// LoginConfig is a file of the providers people sign in with to read
	// (see login.Config); empty leaves reading open.
	LoginConfig string
	// SessionKey signs sessions, at least 32 characters; empty is a random
	// one, so sessions end when the UI restarts and hold on one replica only.
	SessionKey string
	Version    string
}

// Check reports everything missing from c.
func (c Config) Check() error {
	var errs []error
	if c.KeysDir == "" && c.OIDCConfig == "" {
		errs = append(errs, errors.New("--keys-dir or --oidc-config is required, or no pipeline could record"))
	}
	if _, err := Address(c.Port); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Address turns a port as written (8080, :8080, or host:8080) into the
// address to listen on. Empty is DefaultPort.
func Address(port string) (string, error) {
	if port == "" {
		port = DefaultPort
	}
	host, p := "", port
	if i := strings.LastIndex(port, ":"); i >= 0 {
		host, p = port[:i], port[i+1:]
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 0 || n > 65535 {
		return "", fmt.Errorf("port %q: a number from 1 to 65535, like 8080 (0 picks a free one)", port)
	}
	return host + ":" + strconv.Itoa(n), nil
}

// Run serves the UI until ctx ends. ready, when set, is told the address.
func Run(ctx context.Context, c Config, log *slog.Logger, ready func(addr string)) error {
	if err := c.Check(); err != nil {
		return err
	}
	a, err := authenticator(c, log)
	if err != nil {
		return err
	}
	l, err := signIn(c, log)
	if err != nil {
		return err
	}
	st, closeStore, err := open(ctx, c.DatabaseURL, log)
	if err != nil {
		return err
	}
	defer closeStore()

	srv := &http.Server{
		Handler:           (&server.Server{Store: st, Auth: a, Login: l, Web: web.FS(), Log: log}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	addr, _ := Address(c.Port) // checked above
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Info("serving", "address", ln.Addr().String(), "version", c.Version)
	if ready != nil {
		ready(ln.Addr().String())
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// authenticator accepts what c configures: keys, tokens, or both.
func authenticator(c Config, log *slog.Logger) (auth.Either, error) {
	var a auth.Either
	var err error
	if c.KeysDir != "" {
		if a.Keys, err = auth.LoadKeys(c.KeysDir); err != nil {
			return a, err
		}
		log.Info("API keys", "names", a.Keys.Names())
	}
	if c.OIDCConfig != "" {
		if a.Tokens, err = auth.LoadOIDC(c.OIDCConfig); err != nil {
			return a, err
		}
	}
	return a, nil
}

// signIn is how people sign in to read, when c configures it.
func signIn(c Config, log *slog.Logger) (*login.Login, error) {
	if c.LoginConfig == "" {
		return nil, nil
	}
	key := []byte(c.SessionKey)
	if len(key) == 0 {
		log.Warn("sessions are signed with a random key: they end when the UI restarts and hold on this replica only; set WAAS_UI_SESSION_KEY to keep them")
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		key = []byte(base64.RawStdEncoding.EncodeToString(b))
	}
	l, err := login.Load(c.LoginConfig, key)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(l.Providers()))
	for _, p := range l.Providers() {
		names = append(names, p.Name)
	}
	log.Info("sign-in", "providers", names)
	return l, nil
}

// open is the store at url, and how to close it.
func open(ctx context.Context, url string, log *slog.Logger) (store.Store, func(), error) {
	if url == "" {
		log.Warn("deployments are kept in memory and lost when the UI stops: set --database-url to keep them")
		return &store.Memory{}, func() {}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pg, err := store.Open(ctx, url)
	if err != nil {
		return nil, nil, err
	}
	return pg, pg.Close, nil
}

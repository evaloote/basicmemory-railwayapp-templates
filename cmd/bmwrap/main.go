// Command bmwrap runs basic-memory behind a bearer-token proxy.
//
// It is the container entrypoint: it prepares the volume, starts basic-memory on
// loopback as an unprivileged user, and serves the authenticated proxy on $PORT.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/evaloote/basicmemory-railway-template/internal/config"
	"github.com/evaloote/basicmemory-railway-template/internal/proxy"
	"github.com/evaloote/basicmemory-railway-template/internal/supervisor"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bmwrap:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	log := newLogger(cfg.LogLevel)

	if err := supervisor.Prepare(cfg, log); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	upstream := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.UpstreamPort))}
	srv := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler:           proxy.New(upstream, cfg.AuthToken, log),
		ReadHeaderTimeout: 10 * time.Second,
		// No Read/WriteTimeout: MCP streams are long-lived.
	}

	errc := make(chan error, 2)
	go func() {
		log.Info("proxy listening", "addr", srv.Addr, "upstream", upstream.Host, "transport", cfg.Transport)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			errc <- fmt.Errorf("proxy: %w", err)
		}
	}()
	go func() {
		// Run returns nil on a context-driven stop, an error otherwise.
		errc <- supervisor.Run(ctx, cfg, log)
	}()

	var result error
	select {
	case <-ctx.Done():
		log.Info("shutdown requested")
	case result = <-errc:
		if result != nil {
			log.Error("fatal", "err", result)
		}
	}

	cancel() // stops the upstream (SIGTERM, then SIGKILL after WaitDelay)

	shutdownCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close() // open MCP streams outlived the grace period
	}
	return result
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}

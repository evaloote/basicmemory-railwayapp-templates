package supervisor_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evaloote/basicmemory-railway-template/internal/config"
	"github.com/evaloote/basicmemory-railway-template/internal/supervisor"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func cfgFor(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return config.Config{
		AuthToken:       "0123456789abcdef0123456789abcdef",
		DataDir:         dir,
		HomeDir:         dir + "/home",
		UID:             os.Getuid(),
		GID:             os.Getgid(),
		UpstreamCommand: "sleep",
		Transport:       config.TransportStreamableHTTP,
		UpstreamPort:    8000,
	}
}

func TestEnvironStripsSecretsAndMovesHome(t *testing.T) {
	cfg := cfgFor(t)
	env := supervisor.Environ([]string{
		"AUTH_TOKEN=supersecret", "PORT=3000", "HOME=/root", "PATH=/bin", "BASIC_MEMORY_LOG_LEVEL=DEBUG",
		"RAILWAY_PROJECT_ID=p", "RAILWAY_PRIVATE_DOMAIN=x.internal",
	}, cfg)

	for _, kv := range env {
		if strings.HasPrefix(kv, "AUTH_TOKEN=") || strings.HasPrefix(kv, "PORT=") || strings.HasPrefix(kv, "RAILWAY_") {
			t.Errorf("secret/port/platform var leaked to upstream: %s", kv)
		}
	}
	if !slices.Contains(env, "HOME="+cfg.HomeDir) {
		t.Errorf("HOME not moved onto volume: %v", env)
	}
	if n := countPrefix(env, "HOME="); n != 1 {
		t.Errorf("HOME appears %d times", n)
	}
	if !slices.Contains(env, "PATH=/bin") || !slices.Contains(env, "BASIC_MEMORY_LOG_LEVEL=DEBUG") {
		t.Errorf("operator vars dropped: %v", env)
	}
}

func TestEnvironDefaultsDoNotOverrideOperator(t *testing.T) {
	cfg := cfgFor(t)
	env := supervisor.Environ([]string{"BASIC_MEMORY_DEFAULT_PROJECT=notes"}, cfg)
	if !slices.Contains(env, "BASIC_MEMORY_DEFAULT_PROJECT=notes") {
		t.Errorf("operator value lost: %v", env)
	}
	if countPrefix(env, "BASIC_MEMORY_DEFAULT_PROJECT=") != 1 {
		t.Errorf("default duplicated: %v", env)
	}
	if !slices.Contains(env, "BASIC_MEMORY_NO_PROMOS=1") {
		t.Errorf("default missing: %v", env)
	}
}

func TestPrepareCreatesLayout(t *testing.T) {
	cfg := cfgFor(t)
	if err := supervisor.Prepare(cfg, quiet); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{cfg.HomeDir, cfg.DataDir + "/basic-memory"} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			t.Errorf("%s missing: %v", d, err)
		}
	}
}

func TestRunStopsOnContextCancelWithoutError(t *testing.T) {
	cfg := cfgFor(t)
	cfg.UpstreamCommand = "sleep"
	// UpstreamArgs yields "mcp ..." which sleep rejects; use a script instead.
	script := cfg.DataDir + "/fake"
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntrap 'exit 0' TERM\nwhile true; do sleep 0.1; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.UpstreamCommand = script

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- supervisor.Run(ctx, cfg, quiet) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("clean stop returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("upstream not stopped after cancel")
	}
}

func TestRunReportsUnexpectedExit(t *testing.T) {
	cfg := cfgFor(t)
	script := cfg.DataDir + "/crash"
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.UpstreamCommand = script
	if err := supervisor.Run(context.Background(), cfg, quiet); err == nil {
		t.Fatal("expected error when upstream exits on its own")
	}
}

func countPrefix(env []string, p string) int {
	n := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, p) {
			n++
		}
	}
	return n
}

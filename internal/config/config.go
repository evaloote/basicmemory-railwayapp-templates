// Package config loads and validates bmwrap settings from the environment.
package config

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	// MinTokenLength is the shortest accepted AUTH_TOKEN.
	MinTokenLength = 24

	TransportStreamableHTTP = "streamable-http"
	TransportSSE            = "sse"
)

// Config holds validated settings. AuthToken is a secret: never log it.
type Config struct {
	AuthToken string

	// Port is the public listen port (Railway injects PORT).
	Port int

	// Transport is the upstream basic-memory MCP transport.
	Transport string

	// UpstreamPort is the loopback port basic-memory listens on.
	UpstreamPort int

	// DataDir is the volume mount that holds notes, the SQLite DB and config.
	DataDir string

	// HomeDir is HOME for the upstream process. basic-memory keeps
	// memory.db and config.json under $HOME/.basic-memory.
	HomeDir string

	// UID and GID are the unprivileged identity the upstream runs as.
	UID int
	GID int

	// UpstreamCommand is the binary to run.
	UpstreamCommand string

	LogLevel string
}

// Getenv abstracts os.Getenv so tests need no process state.
type Getenv func(string) string

// Load reads the environment and reports every problem at once.
func Load(getenv Getenv) (Config, error) {
	var errs []error
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	num := func(key string, def int) int {
		raw := strings.TrimSpace(getenv(key))
		if raw == "" {
			return def
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("%s must be a non-negative integer, got %q", key, raw))
			return def
		}
		return n
	}

	dataDir := str("DATA_DIR", "/app/data")
	cfg := Config{
		AuthToken:       strings.TrimSpace(getenv("AUTH_TOKEN")),
		Port:            num("PORT", 3000),
		Transport:       str("BM_TRANSPORT", TransportStreamableHTTP),
		UpstreamPort:    num("BM_UPSTREAM_PORT", 8000),
		DataDir:         dataDir,
		HomeDir:         str("BM_HOME_DIR", strings.TrimRight(dataDir, "/")+"/home"),
		UID:             num("BM_UID", 1000),
		GID:             num("BM_GID", 1000),
		UpstreamCommand: str("BM_COMMAND", "basic-memory"),
		LogLevel:        strings.ToLower(str("LOG_LEVEL", "info")),
	}

	if len(cfg.AuthToken) < MinTokenLength {
		errs = append(errs, fmt.Errorf("AUTH_TOKEN is required and must be at least %d characters", MinTokenLength))
	}
	switch cfg.Transport {
	case TransportStreamableHTTP, TransportSSE:
	default:
		errs = append(errs, fmt.Errorf("BM_TRANSPORT must be %q or %q, got %q", TransportStreamableHTTP, TransportSSE, cfg.Transport))
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		errs = append(errs, fmt.Errorf("PORT out of range: %d", cfg.Port))
	}
	if cfg.UpstreamPort < 1 || cfg.UpstreamPort > 65535 {
		errs = append(errs, fmt.Errorf("BM_UPSTREAM_PORT out of range: %d", cfg.UpstreamPort))
	}
	for k, v := range map[string]int{"BM_UID": cfg.UID, "BM_GID": cfg.GID} {
		// 0 is root: the upstream must never run privileged.
		if v < 1 || v > math.MaxInt32 {
			errs = append(errs, fmt.Errorf("%s must be between 1 and %d, got %d", k, math.MaxInt32, v))
		}
	}
	if cfg.Port == cfg.UpstreamPort {
		errs = append(errs, errors.New("PORT and BM_UPSTREAM_PORT must differ"))
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", cfg.LogLevel))
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

// UpstreamArgs returns the basic-memory CLI arguments for this config.
func (c Config) UpstreamArgs() []string {
	return []string{
		"mcp",
		"--transport", c.Transport,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(c.UpstreamPort),
	}
}

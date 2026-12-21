package config_test

import (
	"strings"
	"testing"

	"github.com/evaloote/basicmemory-railway-template/internal/config"
)

func env(m map[string]string) config.Getenv {
	return func(k string) string { return m[k] }
}

const goodToken = "0123456789abcdef0123456789abcdef"

func TestLoadDefaults(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"AUTH_TOKEN": goodToken}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 3000 || cfg.UpstreamPort != 8000 {
		t.Errorf("ports = %d/%d", cfg.Port, cfg.UpstreamPort)
	}
	if cfg.Transport != config.TransportStreamableHTTP {
		t.Errorf("transport = %q", cfg.Transport)
	}
	if cfg.HomeDir != "/app/data/home" {
		t.Errorf("home = %q", cfg.HomeDir)
	}
	if cfg.UID != 1000 || cfg.GID != 1000 {
		t.Errorf("uid/gid = %d/%d", cfg.UID, cfg.GID)
	}
}

func TestLoadRailwayPort(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"AUTH_TOKEN": goodToken, "PORT": "8080"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 {
		t.Errorf("port = %d", cfg.Port)
	}
}

func TestLoadRejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"missing token", map[string]string{}, "AUTH_TOKEN"},
		{"short token", map[string]string{"AUTH_TOKEN": "short"}, "AUTH_TOKEN"},
		{"bad transport", map[string]string{"AUTH_TOKEN": goodToken, "BM_TRANSPORT": "stdio"}, "BM_TRANSPORT"},
		{"non numeric port", map[string]string{"AUTH_TOKEN": goodToken, "PORT": "abc"}, "PORT"},
		{"port clash", map[string]string{"AUTH_TOKEN": goodToken, "PORT": "8000"}, "must differ"},
		{"root uid", map[string]string{"AUTH_TOKEN": goodToken, "BM_UID": "0"}, "BM_UID"},
		{"root gid", map[string]string{"AUTH_TOKEN": goodToken, "BM_GID": "0"}, "BM_GID"},
		{"bad log level", map[string]string{"AUTH_TOKEN": goodToken, "LOG_LEVEL": "loud"}, "LOG_LEVEL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Load(env(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want mention of %q", err, tt.want)
			}
		})
	}
}

func TestErrorNeverLeaksToken(t *testing.T) {
	_, err := config.Load(env(map[string]string{"AUTH_TOKEN": "tooshort-secret", "PORT": "abc"}))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "tooshort-secret") {
		t.Errorf("error leaks token: %v", err)
	}
}

func TestUpstreamArgs(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"AUTH_TOKEN": goodToken, "BM_TRANSPORT": "sse"}))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(cfg.UpstreamArgs(), " ")
	want := "mcp --transport sse --host 127.0.0.1 --port 8000"
	if got != want {
		t.Errorf("args = %q, want %q", got, want)
	}
}

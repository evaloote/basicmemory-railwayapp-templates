// Package proxy is a bearer-token authenticating reverse proxy for MCP traffic.
package proxy

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

const healthPath = "/health"

// New returns a handler that serves /health unauthenticated and forwards every
// other request to upstream once the bearer token matches.
//
// Streaming is never buffered (FlushInterval -1) because MCP uses long-lived
// SSE and chunked responses.
func New(upstream *url.URL, token string, log *slog.Logger) http.Handler {
	rp := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.Out.Host = upstream.Host
			// The upstream is loopback-only; do not forward the caller's
			// credentials or proxy chain to it.
			r.Out.Header.Del("Authorization")
			r.Out.Header.Del("X-Forwarded-For")
			r.Out.Header.Del("X-Forwarded-Host")
			r.Out.Header.Del("X-Forwarded-Proto")
		},
		FlushInterval: -1,
		ErrorLog:      slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return // client went away
			}
			log.Warn("upstream error", "path", r.URL.Path, "err", err)
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
		},
	}

	want := sha256.Sum256([]byte(token))

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+healthPath, health(upstream, log))
	mux.Handle("/", authenticate(want, rp))
	return mux
}

// authenticate rejects requests without the exact bearer token. It compares
// SHA-256 digests so the comparison is constant-time regardless of length.
func authenticate(want [sha256.Size]byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(bearer(r)))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="basic-memory"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(tok)
}

// health reports 200 only when the upstream accepts TCP connections, so Railway
// does not route traffic before basic-memory has finished starting.
func health(upstream *url.URL, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", upstream.Host)
		status, body := http.StatusOK, map[string]string{"status": "ok"}
		if err != nil {
			log.Debug("health: upstream not ready", "err", err)
			status, body = http.StatusServiceUnavailable, map[string]string{"status": "starting"}
		} else {
			_ = conn.Close()
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
}

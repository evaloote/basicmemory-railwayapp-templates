package proxy_test

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/evaloote/basicmemory-railway-template/internal/proxy"
)

const token = "0123456789abcdef0123456789abcdef"

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func newProxy(t *testing.T, upstream http.Handler) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)
	u, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(proxy.New(u, token, quiet))
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func get(t *testing.T, url, auth string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	return do(t, req)
}

func TestRejectsMissingOrWrongToken(t *testing.T) {
	srv := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("upstream must not be reached")
	}))
	for name, auth := range map[string]string{
		"none":        "",
		"wrong":       "Bearer nope",
		"basic":       "Basic " + token,
		"bare":        token,
		"prefix only": "Bearer " + token[:10],
		"suffixed":    "Bearer " + token + "x",
	} {
		t.Run(name, func(t *testing.T) {
			res := get(t, srv.URL+"/mcp", auth)
			if res.StatusCode != http.StatusUnauthorized {
				t.Errorf("status = %d", res.StatusCode)
			}
			if res.Header.Get("WWW-Authenticate") == "" {
				t.Error("missing WWW-Authenticate")
			}
		})
	}
}

func TestForwardsAuthorizedAndStripsCredentials(t *testing.T) {
	var gotAuth, gotPath, gotBody string
	srv := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Mcp-Session-Id", "abc")
		w.WriteHeader(http.StatusAccepted)
	}))

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{"x":1}`))
	req.Header.Set("Authorization", "bearer "+token) // scheme is case-insensitive
	res := do(t, req)

	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if res.Header.Get("Mcp-Session-Id") != "abc" {
		t.Error("response headers not passed through")
	}
	if gotPath != "/mcp" || gotBody != `{"x":1}` {
		t.Errorf("path=%q body=%q", gotPath, gotBody)
	}
	if gotAuth != "" {
		t.Errorf("Authorization leaked to upstream: %q", gotAuth)
	}
}

func TestStreamsWithoutBuffering(t *testing.T) {
	release := make(chan struct{})
	srv := newProxy(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release // hold the stream open: a buffering proxy would never deliver "first"
		_, _ = io.WriteString(w, "data: second\n\n")
	}))
	defer close(release)

	res := get(t, srv.URL+"/sse", "Bearer "+token)
	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(res.Body).ReadString('\n')
		line <- s
	}()
	select {
	case s := <-line:
		if s != "data: first\n" {
			t.Errorf("first line = %q", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first event not delivered while stream open: proxy is buffering")
	}
}

func TestHealthIsPublicAndReflectsUpstream(t *testing.T) {
	srv := newProxy(t, http.NotFoundHandler())
	res := get(t, srv.URL+"/health", "")
	if res.StatusCode != http.StatusOK {
		t.Errorf("up: status = %d", res.StatusCode)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	u, _ := url.Parse(dead.URL)
	dead.Close()
	p := httptest.NewServer(proxy.New(u, token, quiet))
	defer p.Close()
	res = get(t, p.URL+"/health", "")
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("down: status = %d", res.StatusCode)
	}
}

func TestBadGatewayWhenUpstreamDown(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	u, _ := url.Parse(dead.URL)
	dead.Close()
	p := httptest.NewServer(proxy.New(u, token, quiet))
	defer p.Close()
	res := get(t, p.URL+"/mcp", "Bearer "+token)
	if res.StatusCode != http.StatusBadGateway {
		t.Errorf("status = %d", res.StatusCode)
	}
}

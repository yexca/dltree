package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthzURL(t *testing.T) {
	tests := map[string]string{
		"0.0.0.0:7648":   "http://127.0.0.1:7648/healthz",
		":7648":          "http://127.0.0.1:7648/healthz",
		"[::]:7648":      "http://127.0.0.1:7648/healthz",
		"127.0.0.1:9000": "http://127.0.0.1:9000/healthz",
		"[::1]:9000":     "http://[::1]:9000/healthz",
	}
	for addr, want := range tests {
		if got, err := healthzURL(addr); err != nil || got != want {
			t.Errorf("healthzURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	for _, addr := range []string{"7648", "127.0.0.1", "127.0.0.1:0"} {
		if _, err := healthzURL(addr); err == nil {
			t.Errorf("healthzURL(%q) accepted", addr)
		}
	}
}

func runHealth(t *testing.T, addr string, args ...string) (int, string) {
	t.Helper()
	t.Setenv("DLTREE_HTTP_ADDR", addr)
	var stderr bytes.Buffer
	code := run(context.Background(), append([]string{"healthcheck"}, args...), &bytes.Buffer{}, &stderr)
	return code, stderr.String()
}

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	if code, stderr := runHealth(t, addr); code != 0 {
		t.Fatalf("healthy server: exit %d, %s", code, stderr)
	}
	status = http.StatusServiceUnavailable
	if code, _ := runHealth(t, addr); code != 1 {
		t.Fatalf("503: exit %d, want 1", code)
	}
	if code, _ := runHealth(t, addr, "extra"); code != 2 {
		t.Fatalf("extra argument: exit %d, want 2", code)
	}
}

func TestHealthcheckDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()
	if code, _ := runHealth(t, addr); code != 1 {
		t.Fatalf("closed port: exit %d, want 1", code)
	}
}

func TestHealthcheckTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	start := time.Now()
	code, _ := runHealth(t, strings.TrimPrefix(srv.URL, "http://"))
	if code != 1 {
		t.Fatalf("hanging server: exit %d, want 1", code)
	}
	if d := time.Since(start); d < healthcheckTimeout || d > healthcheckTimeout+2*time.Second {
		t.Fatalf("gave up after %s, want about %s", d, healthcheckTimeout)
	}
}

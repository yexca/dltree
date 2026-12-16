package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/yexca/dltree/backend/internal/config"
)

// healthcheckTimeout bounds the whole /healthz request.
const healthcheckTimeout = 3 * time.Second

// runHealthcheck exits 0 when the local server answers GET /healthz with 200.
// Docker's HEALTHCHECK runs it, so the image needs no curl.
func runHealthcheck(ctx context.Context, args []string, _, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: dltree healthcheck")
		return 2
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "dltree healthcheck: %v\n", err)
		return 1
	}
	url, err := healthzURL(cfg.HTTPAddr)
	if err != nil {
		fmt.Fprintf(stderr, "dltree healthcheck: %v\n", err)
		return 1
	}
	if err := checkHealth(ctx, url); err != nil {
		fmt.Fprintf(stderr, "dltree healthcheck: %v\n", err)
		return 1
	}
	return 0
}

// healthzURL is the /healthz URL for a listen address. A wildcard or empty
// host becomes 127.0.0.1; a specific host is used as it is.
func healthzURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" || port == "0" {
		return "", fmt.Errorf("DLTREE_HTTP_ADDR %q has no usable port", addr)
	}
	switch strings.Trim(host, "[]") {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(strings.Trim(host, "[]"), port) + "/healthz", nil
}

func checkHealth(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	// No proxy: the server is local.
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz answered %s", resp.Status)
	}
	return nil
}

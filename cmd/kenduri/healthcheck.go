package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// healthTimeout is how long -healthcheck waits for /healthz.
const healthTimeout = 3 * time.Second

// healthURL turns a listen address into the /healthz URL on this machine.
// A wildcard host (empty, 0.0.0.0 or ::) is reached on the loopback address.
func healthURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("-addr %q: %w", addr, err)
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

// checkHealth asks the running server's GET /healthz and returns nil only
// when it answers 200 with "ok". It opens no database and needs no host
// password, so a container can run it as its HEALTHCHECK even though the
// distroless image has no curl or shell.
func checkHealth(addr string, timeout time.Duration) error {
	u, err := healthURL(addr)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: timeout,
		// Never follow a redirect or use a proxy: only this server counts.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}
	resp, err := client.Get(u)
	if err != nil {
		return fmt.Errorf("healthcheck %s: %w", u, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return fmt.Errorf("healthcheck %s: %w", u, err)
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "ok" {
		return fmt.Errorf("healthcheck %s: status %d", u, resp.StatusCode)
	}
	return nil
}

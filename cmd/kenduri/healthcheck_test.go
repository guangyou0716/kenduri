package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHealthURL(t *testing.T) {
	for addr, want := range map[string]string{
		"127.0.0.1:8080": "http://127.0.0.1:8080/healthz",
		"0.0.0.0:8080":   "http://127.0.0.1:8080/healthz",
		":9090":          "http://127.0.0.1:9090/healthz",
		"[::]:8080":      "http://[::1]:8080/healthz",
		"[::1]:8081":     "http://[::1]:8081/healthz",
		"localhost:80":   "http://localhost:80/healthz",
	} {
		got, err := healthURL(addr)
		if err != nil || got != want {
			t.Errorf("healthURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	for _, addr := range []string{"", "8080", "localhost"} {
		if got, err := healthURL(addr); err == nil {
			t.Errorf("healthURL(%q) = %q, want an error", addr, got)
		}
	}
}

func TestCheckHealth(t *testing.T) {
	serve := func(h http.HandlerFunc) (string, func()) {
		srv := httptest.NewServer(h)
		return strings.TrimPrefix(srv.URL, "http://"), srv.Close
	}
	ok := func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) }

	addr, stop := serve(ok)
	if err := checkHealth(addr, time.Second); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	stop()
	// Nothing listens there any more.
	if err := checkHealth(addr, time.Second); err == nil {
		t.Error("stopped server reported healthy")
	}

	for name, h := range map[string]http.HandlerFunc{
		"500":       func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "ok", 500) },
		"not found": func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) },
		"wrong body": func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("<html>proxy error</html>"))
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/healthz", http.StatusFound) },
	} {
		addr, stop := serve(h)
		if err := checkHealth(addr, time.Second); err == nil {
			t.Errorf("%s reported healthy", name)
		}
		stop()
	}

	// A server that never answers fails within the timeout.
	release := make(chan struct{})
	addr, stop = serve(func(w http.ResponseWriter, _ *http.Request) { <-release; ok(w, nil) })
	start := time.Now()
	if err := checkHealth(addr, 200*time.Millisecond); err == nil {
		t.Error("hanging server reported healthy")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("hanging server took %v", d)
	}
	close(release)
	stop()

	if err := checkHealth("nonsense", time.Second); err == nil {
		t.Error("bad address reported healthy")
	}
}

// -healthcheck must not need the host password or touch the database.
func TestHealthcheckNeedsNoPasswordOrDatabase(t *testing.T) {
	t.Setenv("KENDURI_HOST_PASSWORD", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("ok\n"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	db := filepath.Join(dir, "none.db")
	t.Chdir(dir)
	addr := strings.TrimPrefix(srv.URL, "http://")
	if code := runCLI(t, "-healthcheck", "-addr", addr, "-db", db); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Errorf("healthcheck created the database: %v", err)
	}
	srv.Close()
	if code := runCLI(t, "-healthcheck", "-addr", addr, "-db", db); code != 1 {
		t.Errorf("stopped server: exit %d, want 1", code)
	}
}

// runCLI runs this binary again as the kenduri command (see TestMain) and
// returns its exit code.
func runCLI(t *testing.T, args ...string) int {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "KENDURI_TEST_CLI=1", "KENDURI_HOST_PASSWORD=")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		t.Logf("kenduri %s: %s", strings.Join(args, " "), out)
		return ee.ExitCode()
	}
	t.Fatal(err)
	return -1
}

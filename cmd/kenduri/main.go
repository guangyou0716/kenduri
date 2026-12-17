// Command kenduri runs the kenduri RSVP web server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/guangyou0716/kenduri/internal/seed"
	"github.com/guangyou0716/kenduri/internal/store"
	"github.com/guangyou0716/kenduri/internal/web"
)

func main() {
	// Default to localhost. To serve other machines, put kenduri behind an
	// HTTPS proxy and pass -secure-cookie.
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	secureCookie := flag.Bool("secure-cookie", false, "mark the host sign-in cookie Secure (use when served over HTTPS)")
	baseURL := flag.String("base-url", "", "public address for guest links on the Guests page (default: the address the host is using)")
	dbPath := flag.String("db", "kenduri.db", "SQLite database file")
	doSeed := flag.Bool("seed", false, "load a made-up demo kenduri if the database is empty")
	liveEvery := flag.Duration("live-every", web.DefaultLiveEvery, "how often an open dashboard refreshes its totals (1s to 1h)")
	links := flag.String("links", "", "print each household's guest link using this base URL (e.g. http://127.0.0.1:8080) and exit")
	healthcheck := flag.Bool("healthcheck", false, "check that the server on -addr answers GET /healthz, then exit 0 (healthy) or 1 (not healthy); for container health checks")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if *healthcheck {
		if err := checkHealth(*addr, healthTimeout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *links != "" {
		if err := printLinks(*dbPath, *links); err != nil {
			log.Error("links", "err", err)
			os.Exit(1)
		}
		return
	}
	// The password comes from the environment so it stays out of shell
	// history and process listings.
	cfg := web.Config{HostPassword: os.Getenv("KENDURI_HOST_PASSWORD"), SecureCookie: *secureCookie, BaseURL: *baseURL, LiveEvery: *liveEvery}
	if err := run(*addr, *dbPath, *doSeed, cfg, log); err != nil {
		log.Error("kenduri stopped", "err", err)
		os.Exit(1)
	}
}

// printLinks writes "name<TAB>link" for every household of the first event.
// The links are secrets: share each one only with its household.
func printLinks(dbPath, base string) error {
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	e, err := st.FirstEvent(ctx)
	if err != nil {
		return err
	}
	hs, err := st.Households(ctx, e.ID)
	if err != nil {
		return err
	}
	base = strings.TrimRight(base, "/")
	for _, h := range hs {
		fmt.Printf("%s\t%s/i/%s\n", h.Name, base, h.Code)
	}
	return nil
}

func run(addr, dbPath string, doSeed bool, cfg web.Config, log *slog.Logger) error {
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	h, err := web.New(st, time.Now, log, cfg)
	if errors.Is(err, web.ErrWeakPassword) {
		return errors.New("set KENDURI_HOST_PASSWORD to a host password of at least 12 characters")
	}
	if errors.Is(err, web.ErrLiveEvery) {
		return fmt.Errorf("-live-every: %w", err)
	}
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if doSeed {
		loaded, err := seed.Load(ctx, st, time.Now())
		if err != nil {
			return err
		}
		log.Info("seed", "loaded", loaded)
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "addr", "http://"+addr)
	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

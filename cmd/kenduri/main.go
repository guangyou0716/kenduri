// Command kenduri runs the kenduri RSVP web server.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/guangyou0716/kenduri/internal/seed"
	"github.com/guangyou0716/kenduri/internal/store"
	"github.com/guangyou0716/kenduri/internal/web"
)

func main() {
	// Default to localhost: the host dashboard has no sign-in yet.
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	dbPath := flag.String("db", "kenduri.db", "SQLite database file")
	doSeed := flag.Bool("seed", false, "load a made-up demo kenduri if the database is empty")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*addr, *dbPath, *doSeed, log); err != nil {
		log.Error("kenduri stopped", "err", err)
		os.Exit(1)
	}
}

func run(addr, dbPath string, doSeed bool, log *slog.Logger) error {
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if doSeed {
		loaded, err := seed.Load(ctx, st, time.Now())
		if err != nil {
			return err
		}
		log.Info("seed", "loaded", loaded)
	}
	h, err := web.New(st, time.Now, log)
	if err != nil {
		return err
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

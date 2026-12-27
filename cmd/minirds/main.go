// Command minirds runs one MiniRDS database node.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AdvaithMahendrakar12/mini-rds/internal/server"
	"github.com/AdvaithMahendrakar12/mini-rds/internal/store"
	"github.com/AdvaithMahendrakar12/mini-rds/internal/wal"
)

func main() {
	addr := flag.String("addr", ":8080", "address to listen on")
	dataDir := flag.String("data", "data", "directory for the write-ahead log")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*addr, *dataDir, logger); err != nil {
		logger.Error("minirds stopped", "err", err)
		os.Exit(1)
	}
}

func run(addr, dataDir string, logger *slog.Logger) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	walPath := filepath.Join(dataDir, "wal.log")

	start := time.Now()
	s, err := store.Open(walPath, wal.Options{})
	if err != nil {
		return err
	}
	defer s.Close()
	logger.Info("recovered from log", "path", walPath, "took", time.Since(start))

	// ctx is cancelled when the process gets Ctrl+C or SIGTERM (what
	// Kubernetes sends before stopping a pod).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{
		Addr:              addr,
		Handler:           server.New(s, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("listening", "addr", addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"seed-germination-roll-audit/internal/app"
	"seed-germination-roll-audit/internal/clock"
	"seed-germination-roll-audit/internal/httpapi"
	"seed-germination-roll-audit/internal/outbox"
	"seed-germination-roll-audit/internal/storage"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	address := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	databasePath := flag.String("db", "seed-audit.db", "SQLite database path")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	store, err := storage.Open(*databasePath)
	if err != nil {
		return fmt.Errorf("startup storage validation: %w", err)
	}
	defer store.Close()
	timeSource := clock.System{}
	service := app.New(store, timeSource)
	publisher := &outbox.JSONPublisher{Writer: os.Stdout}
	dispatcher := outbox.Dispatcher{Store: store, Clock: timeSource, Publisher: publisher, BatchSize: 100}
	if count, err := dispatcher.Drain(context.Background()); err != nil {
		logger.Warn("initial outbox recovery failed", "error", err)
	} else if count > 0 {
		logger.Info("recovered outbox events", "count", count)
	}
	server := &http.Server{Addr: *address, Handler: httpapi.New(service), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go runDispatcher(ctx, logger, dispatcher)
	errChannel := make(chan error, 1)
	go func() {
		logger.Info("seed audit server listening", "address", *address, "database", *databasePath)
		errChannel <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return nil
	case err := <-errChannel:
		if err == http.ErrServerClosed {
			return nil
		}
		return fmt.Errorf("HTTP server: %w", err)
	}
}

func runDispatcher(ctx context.Context, logger *slog.Logger, dispatcher outbox.Dispatcher) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			count, err := dispatcher.Drain(ctx)
			if err != nil {
				logger.Warn("outbox delivery failed", "error", err)
				continue
			}
			if count > 0 {
				logger.Info("published conclusion events", "count", count)
			}
		}
	}
}

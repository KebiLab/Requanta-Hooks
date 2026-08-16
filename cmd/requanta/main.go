package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/KebiLab/Requanta-Hooks/internal/config"
	"github.com/KebiLab/Requanta-Hooks/internal/events"
	"github.com/KebiLab/Requanta-Hooks/internal/httpapi"
	"github.com/KebiLab/Requanta-Hooks/internal/store"
	"github.com/KebiLab/Requanta-Hooks/internal/web"
)

var version = "dev"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load(logger)

	storage, err := store.Open(cfg.DataFile, cfg.MaxEvents)
	if err != nil {
		logger.Error("failed to open data store", "error", err, "path", cfg.DataFile)
		os.Exit(1)
	}
	broker := events.NewBroker()
	handler := httpapi.New(httpapi.Options{
		Store:         storage,
		Broker:        broker,
		Logger:        logger,
		BaseURL:       cfg.BaseURL,
		MaxBodyBytes:  cfg.MaxBodyBytes,
		ReplayTimeout: cfg.ReplayTimeout,
		Version:       version,
		Frontend:      web.Handler(),
	})

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	shutdownSignals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("requanta hooks started", "addr", cfg.Addr, "version", version)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	select {
	case <-shutdownSignals.Done():
	case err := <-serverErrors:
		logger.Error("server stopped unexpectedly", "error", err)
		return
	}
	logger.Info("shutting down")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}

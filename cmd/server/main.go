package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"uptime-monitor/internal/config"
	"uptime-monitor/internal/handler"
	"uptime-monitor/internal/repository"
	"uptime-monitor/internal/service"
)

const (
	migrationsDir   = "migrations"
	startupTimeout  = 10 * time.Second
	shutdownTimeout = 15 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))

	if cfg.RunMigrations {
		logger.Info("running database migrations", "dir", migrationsDir)
		if err := repository.RunMigrations(cfg.DatabaseURL, migrationsDir); err != nil {
			return fmt.Errorf("run migrations: %w", err)
		}
		logger.Info("database migrations applied")
	}

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), startupTimeout)
	defer cancelStartup()

	pool, err := pgxpool.New(startupCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create db pool: %w", err)
	}
	defer pool.Close()

	if err := pool.Ping(startupCtx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	monitorRepo := repository.NewPostgresMonitorRepository(pool)
	checkRepo := repository.NewPostgresCheckRepository(pool)
	monitorSvc := service.NewMonitorService(monitorRepo, checkRepo)
	apiHandler := handler.New(monitorSvc, pool.Ping, logger, cfg.InstanceID, cfg.AppVersion)

	srv := &http.Server{
		Addr:              fmt.Sprintf("0.0.0.0:%d", cfg.Port),
		Handler:           apiHandler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stopSignals()

	workerCtx, cancelWorker := context.WithCancel(context.Background())
	defer cancelWorker()

	var workerDone chan struct{}
	if cfg.EnableWorker {
		checker := service.NewChecker(monitorRepo, checkRepo, logger, service.CheckerConfig{
			Timeout:       cfg.CheckTimeout,
			PoolSize:      cfg.WorkerPoolSize,
			RetentionDays: cfg.CheckRetentionDays,
		})
		workerDone = make(chan struct{})
		go func() {
			defer close(workerDone)
			checker.Run(workerCtx)
		}()
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening",
			"addr", srv.Addr,
			"instance_id", cfg.InstanceID,
			"version", cfg.AppVersion,
			"worker_enabled", cfg.EnableWorker,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	var runErr error
	select {
	case err := <-serverErr:
		if err != nil {
			runErr = fmt.Errorf("http server: %w", err)
		}
	case <-sigCtx.Done():
		logger.Info("shutdown signal received")
	}

	// Stop accepting new requests and drain in-flight HTTP handlers first.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown error", "error", err)
		if runErr == nil {
			runErr = fmt.Errorf("http shutdown: %w", err)
		}
	}

	// Then stop the worker scheduler and wait for in-flight checks to finish.
	if workerDone != nil {
		cancelWorker()
		workerWaitCtx, cancelWorkerWait := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancelWorkerWait()

		select {
		case <-workerDone:
		case <-workerWaitCtx.Done():
			logger.Warn("timed out waiting for worker shutdown")
		}
	}

	logger.Info("server stopped cleanly")
	return runErr
}

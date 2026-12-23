package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	Port               int
	DatabaseURL        string
	EnableWorker       bool
	RunMigrations      bool
	LogLevel           slog.Level
	CheckTimeout       time.Duration
	WorkerPoolSize     int
	CheckRetentionDays int
	AppVersion         string
	InstanceID         string
}

// Load reads configuration from environment variables and applies defaults.
func Load() (Config, error) {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	port, err := getEnvInt("PORT", 8080)
	if err != nil {
		return Config{}, err
	}
	if port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("PORT must be between 1 and 65535, got %d", port)
	}

	enableWorker, err := getEnvBool("ENABLE_WORKER", false)
	if err != nil {
		return Config{}, err
	}

	runMigrations, err := getEnvBool("RUN_MIGRATIONS", false)
	if err != nil {
		return Config{}, err
	}

	logLevel, err := parseLogLevel(getEnvString("LOG_LEVEL", "info"))
	if err != nil {
		return Config{}, err
	}

	checkTimeoutSec, err := getEnvInt("CHECK_TIMEOUT_SECONDS", 10)
	if err != nil {
		return Config{}, err
	}
	if checkTimeoutSec <= 0 {
		return Config{}, fmt.Errorf("CHECK_TIMEOUT_SECONDS must be positive, got %d", checkTimeoutSec)
	}

	workerPoolSize, err := getEnvInt("WORKER_POOL_SIZE", 10)
	if err != nil {
		return Config{}, err
	}
	if workerPoolSize <= 0 {
		return Config{}, fmt.Errorf("WORKER_POOL_SIZE must be positive, got %d", workerPoolSize)
	}

	retentionDays, err := getEnvInt("CHECK_RETENTION_DAYS", 30)
	if err != nil {
		return Config{}, err
	}
	if retentionDays <= 0 {
		return Config{}, fmt.Errorf("CHECK_RETENTION_DAYS must be positive, got %d", retentionDays)
	}

	instanceID := getEnvString("INSTANCE_ID", "")
	if instanceID == "" {
		hostname, hostErr := os.Hostname()
		if hostErr != nil || hostname == "" {
			instanceID = "unknown"
		} else {
			instanceID = hostname
		}
	}

	return Config{
		Port:               port,
		DatabaseURL:        dbURL,
		EnableWorker:       enableWorker,
		RunMigrations:      runMigrations,
		LogLevel:           logLevel,
		CheckTimeout:       time.Duration(checkTimeoutSec) * time.Second,
		WorkerPoolSize:     workerPoolSize,
		CheckRetentionDays: retentionDays,
		AppVersion:         getEnvString("APP_VERSION", "0.1.0"),
		InstanceID:         instanceID,
	}, nil
}

func getEnvString(key, fallback string) string {
	val, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

func getEnvInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s: %w", key, err)
	}
	return val, nil
}

func getEnvBool(key string, fallback bool) (bool, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("invalid boolean for %s: %w", key, err)
	}
	return val, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(raw) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid LOG_LEVEL %q (expected debug, info, warn, or error)", raw)
	}
}

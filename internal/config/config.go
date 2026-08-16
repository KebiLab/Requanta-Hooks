package config

import (
	"log/slog"
	"os"
	"strconv"
	"time"
)

const (
	defaultAddr          = ":8080"
	defaultDataFile      = "data/requanta.json"
	defaultMaxBodyBytes  = int64(1 << 20)
	defaultMaxEvents     = 500
	defaultReplayTimeout = 15 * time.Second
)

// Config contains all runtime settings for the Requanta server.
type Config struct {
	Addr          string
	BaseURL       string
	DataFile      string
	MaxBodyBytes  int64
	MaxEvents     int
	ReplayTimeout time.Duration
}

// Load reads configuration from environment variables and applies safe defaults.
func Load(logger *slog.Logger) Config {
	return Config{
		Addr:          stringValue("REQUANTA_ADDR", defaultAddr),
		BaseURL:       stringValue("REQUANTA_BASE_URL", ""),
		DataFile:      stringValue("REQUANTA_DATA_FILE", defaultDataFile),
		MaxBodyBytes:  int64Value(logger, "REQUANTA_MAX_BODY_BYTES", defaultMaxBodyBytes),
		MaxEvents:     intValue(logger, "REQUANTA_MAX_EVENTS", defaultMaxEvents),
		ReplayTimeout: durationValue(logger, "REQUANTA_REPLAY_TIMEOUT", defaultReplayTimeout),
	}
}

func stringValue(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func intValue(logger *slog.Logger, key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		logger.Warn("invalid integer environment value; using default", "key", key, "value", value, "default", fallback)
		return fallback
	}
	return parsed
}

func int64Value(logger *slog.Logger, key string, fallback int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		logger.Warn("invalid integer environment value; using default", "key", key, "value", value, "default", fallback)
		return fallback
	}
	return parsed
}

func durationValue(logger *slog.Logger, key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		logger.Warn("invalid duration environment value; using default", "key", key, "value", value, "default", fallback)
		return fallback
	}
	return parsed
}

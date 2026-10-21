// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/zhenbo/duty-attendance/internal/auth"
)

const (
	defaultListenAddress = "127.0.0.1:8080"
	defaultDatabasePath  = "./data/attendance.db"
	defaultLogLevel      = "info"
	defaultAdminUsername = "admin"
)

// Config contains the application's complete runtime configuration.
type Config struct {
	ListenAddress          string
	DatabasePath           string
	BootstrapAdminUsername string
	BootstrapAdminPassword string
	CookieSecure           bool
	LogLevel               slog.Level
}

// Load reads and validates configuration without mutating process state.
func Load() (Config, error) {
	cfg := Config{
		ListenAddress:          envOrDefault("LISTEN_ADDR", defaultListenAddress),
		DatabasePath:           envOrDefault("DATABASE_PATH", defaultDatabasePath),
		BootstrapAdminUsername: envOrDefault("BOOTSTRAP_ADMIN_USERNAME", defaultAdminUsername),
		BootstrapAdminPassword: os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
	}

	if _, _, err := net.SplitHostPort(cfg.ListenAddress); err != nil {
		return Config{}, fmt.Errorf("invalid LISTEN_ADDR: %w", err)
	}

	if strings.TrimSpace(cfg.DatabasePath) == "" {
		return Config{}, errors.New("DATABASE_PATH must not be empty")
	}

	username, err := auth.NormalizeUsername(cfg.BootstrapAdminUsername)
	if err != nil {
		return Config{}, fmt.Errorf("invalid BOOTSTRAP_ADMIN_USERNAME: %w", err)
	}
	cfg.BootstrapAdminUsername = username

	secureValue, err := strconv.ParseBool(envOrDefault("COOKIE_SECURE", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid COOKIE_SECURE: %w", err)
	}

	cfg.CookieSecure = secureValue
	cfg.LogLevel, err = parseLogLevel(envOrDefault("LOG_LEVEL", defaultLogLevel))
	if err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	return value
}

func parseLogLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid LOG_LEVEL %q", value)
	}
}

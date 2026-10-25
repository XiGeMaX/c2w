package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/config"
	"github.com/zhenbo/duty-attendance/internal/store"
	"github.com/zhenbo/duty-attendance/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("application stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	return runArgs(os.Args[1:], os.Stdout)
}

func printCommandUsage(w io.Writer) {
	fmt.Fprint(
		w,
		`Usage:
  duty-attendance

Start the duty attendance web service. The web service accepts no arguments.
Use the separate reset-admin-password command to reset administrator credentials.

Options:
  -h, --help               Show this help text.
`,
	)
}

func runArgs(
	args []string,
	stdout io.Writer,
) error {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		printCommandUsage(stdout)
		return nil
	}
	if len(args) > 0 {
		return fmt.Errorf(
			"unknown argument %q; the web service accepts no arguments",
			args[0],
		)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading configuration: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	startupContext, startupCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer startupCancel()

	persistence, err := store.Open(startupContext, cfg.DatabasePath)
	if err != nil {
		return fmt.Errorf("opening persistence: %w", err)
	}
	defer persistence.Close()

	if err := bootstrapAdmin(startupContext, persistence); err != nil {
		return err
	}

	app, err := web.New(persistence, cfg, logger)
	if err != nil {
		return fmt.Errorf("building web server: %w", err)
	}

	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	shutdownSignal, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "address", cfg.ListenAddress)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serving http: %w", err)
		}
	case <-shutdownSignal.Done():
		logger.Info("shutdown signal received")
	}

	shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()

	if err := server.Shutdown(shutdownContext); err != nil {
		return fmt.Errorf("shutting down http server: %w", err)
	}

	return nil
}

func bootstrapAdmin(
	ctx context.Context,
	persistence *store.Store,
) error {
	_, err := persistence.AdminAccount(ctx)
	if err == nil {
		return nil
	}
	if !errors.Is(err, store.ErrNotConfigured) {
		return fmt.Errorf("checking administrator account: %w", err)
	}
	if len([]rune(auth.DefaultAdminPassword)) < auth.MinimumPasswordLength {
		return fmt.Errorf(
			"default administrator password must contain at least %d characters",
			auth.MinimumPasswordLength,
		)
	}

	hash, err := auth.HashPassword(auth.DefaultAdminPassword)
	if err != nil {
		return fmt.Errorf("hashing default administrator password: %w", err)
	}

	created, err := persistence.BootstrapAdmin(ctx, auth.DefaultAdminUsername, hash)
	if err != nil {
		return err
	}
	if created {
		slog.Warn(
			"administrator account created with default credentials; change the password immediately",
			"username",
			auth.DefaultAdminUsername,
		)
	}

	return nil
}

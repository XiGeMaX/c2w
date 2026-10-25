package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/config"
	"github.com/zhenbo/duty-attendance/internal/store"
)

const resetAdminPasswordCommand = "reset-admin-password"

func printCommandUsage(w io.Writer) {
	fmt.Fprintf(
		w,
		`Usage:
  duty-attendance
  duty-attendance reset-admin-password [--password-stdin]

Commands:
  (no command)             Start the web server.
  reset-admin-password     Reset the sole administrator password and revoke
                           every administrator session.

Options:
  --password-stdin         Read one new password from standard input.
  -h, --help               Show this help text.
`,
	)
}

func resetAdminPassword(
	cfg config.Config,
	args []string,
	stdin io.Reader,
	stdout io.Writer,
	terminalFD int,
) error {
	password, err := readResetPassword(args, stdin, stdout, terminalFD)
	if err != nil {
		return err
	}

	if cfg.DatabasePath != ":memory:" {
		if _, err := os.Stat(cfg.DatabasePath); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf(
					"database %q does not exist; check DATABASE_PATH",
					cfg.DatabasePath,
				)
			}
			return fmt.Errorf("checking database %q: %w", cfg.DatabasePath, err)
		}
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hashing new administrator password: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	persistence, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return fmt.Errorf("opening persistence: %w", err)
	}
	defer persistence.Close()

	username, err := persistence.ResetAdminPassword(ctx, hash)
	if errors.Is(err, store.ErrNotConfigured) {
		return errors.New("administrator account is not initialized; start the service once first")
	}
	if err != nil {
		return err
	}

	fmt.Fprintf(
		stdout,
		"管理员 %s 的密码已重置，全部管理员会话已失效。\n",
		username,
	)

	return nil
}

func readResetPassword(
	args []string,
	stdin io.Reader,
	stdout io.Writer,
	terminalFD int,
) (string, error) {
	var password string

	switch {
	case len(args) == 0:
		if terminalFD < 0 || !term.IsTerminal(terminalFD) {
			return "", errors.New(
				"standard input is not a terminal; use --password-stdin",
			)
		}

		fmt.Fprint(stdout, "新管理员密码: ")
		first, err := term.ReadPassword(terminalFD)
		fmt.Fprintln(stdout)
		if err != nil {
			return "", fmt.Errorf("reading new administrator password: %w", err)
		}

		fmt.Fprint(stdout, "再次输入新密码: ")
		second, err := term.ReadPassword(terminalFD)
		fmt.Fprintln(stdout)
		if err != nil {
			return "", fmt.Errorf("confirming new administrator password: %w", err)
		}
		if string(first) != string(second) {
			return "", errors.New("两次输入的密码不一致")
		}
		password = string(first)
	case len(args) == 1 && args[0] == "--password-stdin":
		reader := bufio.NewReader(io.LimitReader(stdin, 64<<10))
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("reading new administrator password: %w", err)
		}
		password = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	default:
		return "", errors.New(
			"usage: duty-attendance reset-admin-password [--password-stdin]",
		)
	}

	if utf8.RuneCountInString(password) < auth.MinimumPasswordLength {
		return "", fmt.Errorf(
			"administrator password must contain at least %d characters",
			auth.MinimumPasswordLength,
		)
	}

	return password, nil
}

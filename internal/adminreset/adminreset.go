// Package adminreset resets the administrator password from a local command.
package adminreset

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/config"
	"github.com/zhenbo/duty-attendance/internal/store"
)

const (
	generatedPasswordLength = 12
	passwordAlphabet        = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	passwordByteLimit       = byte(256 - 256%len(passwordAlphabet))
)

// Run generates a random password and applies it without stopping the web server.
func Run(cfg config.Config, args []string, stdout io.Writer) error {
	if len(args) > 0 {
		return errors.New("usage: reset-admin-password")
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

	password, err := generatePassword()
	if err != nil {
		return fmt.Errorf("generating administrator password: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hashing generated administrator password: %w", err)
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

	if _, err := fmt.Fprintf(
		stdout,
		"管理员 %s 的密码已重置，全部管理员会话已失效。\n新密码：%s\n请立即登录并妥善保存；关闭终端后无法再次查看。\n",
		username,
		password,
	); err != nil {
		return fmt.Errorf("writing generated administrator password: %w", err)
	}

	return nil
}

func generatePassword() (string, error) {
	password := make([]byte, 0, generatedPasswordLength)
	randomBytes := make([]byte, 32)

	for len(password) < generatedPasswordLength {
		if _, err := rand.Read(randomBytes); err != nil {
			return "", err
		}
		for _, value := range randomBytes {
			if value >= passwordByteLimit {
				continue
			}
			password = append(
				password,
				passwordAlphabet[int(value)%len(passwordAlphabet)],
			)
			if len(password) == generatedPasswordLength {
				break
			}
		}
	}

	return string(password), nil
}

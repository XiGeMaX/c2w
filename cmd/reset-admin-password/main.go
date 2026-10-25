package main

import (
	"fmt"
	"io"
	"os"

	"github.com/zhenbo/duty-attendance/internal/adminreset"
	"github.com/zhenbo/duty-attendance/internal/config"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(
	args []string,
	stdout io.Writer,
) error {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		printUsage(stdout)
		return nil
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading configuration: %w", err)
	}

	return adminreset.Run(cfg, args, stdout)
}

func printUsage(w io.Writer) {
	fmt.Fprint(
		w,
		`Usage:
  reset-admin-password

Generate a 12-character random password, reset the sole administrator password,
and revoke every administrator session. The web service may remain running
while this command executes. The generated password is printed once and is not
stored in plaintext.

Options:
  -h, --help               Show this help text.
`,
	)
}

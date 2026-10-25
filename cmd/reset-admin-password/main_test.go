package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunHelpDoesNotLoadConfigurationOrStartServer(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "invalid")

	var output bytes.Buffer
	if err := run([]string{"--help"}, &output); err != nil {
		t.Fatalf("run(--help) error = %v", err)
	}
	if !strings.Contains(output.String(), "The web service may remain running") {
		t.Fatalf("help output = %q", output.String())
	}
}

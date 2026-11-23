package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAppUsesUnifiedConfirmationDialog(t *testing.T) {
	t.Parallel()

	layout, err := os.ReadFile("templates/layout.html")
	if err != nil {
		t.Fatalf("reading layout template: %v", err)
	}
	if !strings.Contains(string(layout), `id="app-confirm-dialog"`) {
		t.Fatal("layout is missing the unified confirmation dialog")
	}

	script, err := os.ReadFile("static/app.js")
	if err != nil {
		t.Fatalf("reading app script: %v", err)
	}
	nativePrompt := regexp.MustCompile(
		`\b(?:window\.)?(?:alert|confirm|prompt)\s*\(`,
	)
	if call := nativePrompt.FindString(string(script)); call != "" {
		t.Fatalf("app script still calls a native browser prompt: %s", call)
	}
	if !strings.Contains(string(script), "function showAppConfirm(") {
		t.Fatal("app script is missing the unified confirmation implementation")
	}
}

//go:build windows && demo_fill

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDemoStartupLogsMissingHelperBeforePromptOrNetwork(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APPDATA", appData)
	// The test executable has no pinned helper and no station token. runDemo
	// must return before touching the desktop or contacting the dashboard.
	result := runDemo()
	if !strings.Contains(result, "agent-desktop.exe") || !strings.Contains(result, demoLogExplorer) {
		t.Fatal("missing actionable startup message")
	}
	contents, err := os.ReadFile(filepath.Join(appData, "OmniaStep2", demoLogName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(contents)
	start, failed, end := strings.Index(text, "[startup]"), strings.Index(text, "[helper_invalid]"), strings.Index(text, "[run_ended]")
	if start < 0 || failed <= start || end <= failed || strings.Contains(text, appData) || strings.Contains(text, "[consent_waiting]") {
		t.Fatal("startup log was missing or exposed local details")
	}
}

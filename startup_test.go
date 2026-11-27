package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenStartupProcess(t *testing.T) {
	if path := os.Getenv("OMNIA_TEST_STARTUP_CONFIG"); path != "" {
		os.Args = []string{"omnia-step2", "-config", path}
		main()
		os.Exit(0)
	}
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(500)
	}))
	defer srv.Close()
	for _, trial := range []struct{ name, token, code string }{
		{"missing", "", "token_missing"}, {"empty", "\n", "token_missing"}, {"malformed", "NEVER_LOG_ME", "invalid_token_format"},
	} {
		t.Run(trial.name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := filepath.Join(dir, "companion.json")
			if err := os.WriteFile(cfg, []byte(fmt.Sprintf(`{"origin":%q}`, srv.URL)), 0600); err != nil {
				t.Fatal(err)
			}
			if trial.name != "missing" {
				if err := os.WriteFile(filepath.Join(dir, "station.token"), []byte(trial.token), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTokenStartupProcess$")
			cmd.Env = append(os.Environ(), "OMNIA_TEST_STARTUP_CONFIG="+cfg)
			stderr, err := cmd.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || !strings.Contains(string(stderr), trial.code) || strings.Contains(string(stderr), "NEVER_LOG_ME") {
				t.Fatalf("expected a nonzero credential failure, got %v: %s", err, stderr)
			}
			data, err := os.ReadFile(filepath.Join(dir, "companion.jsonl"))
			var entry map[string]any
			if err != nil || json.Unmarshal(data, &entry) != nil || entry["level"] != "ERROR" || entry["msg"] != "startup_failed" || entry["code"] != trial.code || strings.Contains(string(data), "NEVER_LOG_ME") {
				t.Fatal("missing or unsafe startup log")
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatal("an invalid token permitted a network request")
	}
}

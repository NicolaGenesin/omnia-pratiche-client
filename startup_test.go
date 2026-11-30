package main

import (
	"bytes"
	"context"
	"encoding/json"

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
	if os.Getenv("OMNIA_TEST_STARTUP") == "1" {
		os.Args = []string{"omnia-step2"}
		main()
		os.Exit(0)
	}
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(500)
	}))
	defer srv.Close()
	for _, trial := range []struct {
		name, code, content string
		write, custom       bool
	}{
		{name: "missing", code: "token_missing"},
		{name: "empty", code: "token_missing", write: true, content: "\n"},
		{name: "custom token path with spaces", code: "token_missing", custom: true},
		{name: "malformed", code: "invalid_token_format", write: true, content: "NEVER_LOG_ME"},
	} {
		t.Run(trial.name, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "OmniaStep2")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			cfg := filepath.Join(dir, "companion.json")
			tokenPath := filepath.Join(dir, "station.token")
			input := fileConfig{Origin: srv.URL, Mode: "pratica_demo", PollSeconds: 2}
			if trial.custom {
				tokenPath = filepath.Join(dir, "custom tokens", "custom.token")
				input.TokenFile = tokenPath
			}
			data, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cfg, data, 0600); err != nil {
				t.Fatal(err)
			}
			if trial.write {
				if err := os.WriteFile(tokenPath, []byte(trial.content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTokenStartupProcess$")
			cmd.Env = append(os.Environ(), "OMNIA_TEST_STARTUP=1", "APPDATA="+base, "XDG_CONFIG_HOME="+base)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Run(); err == nil {
				t.Fatal("expected token failure")
			} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || !strings.Contains(stderr.String(), trial.code) || strings.Contains(stderr.String(), "NEVER_LOG_ME") {
				t.Fatalf("expected a nonzero credential failure, got %v: %s", err, stderr.String())
			}
			if trial.code == "token_missing" {
				for _, want := range []string{"Step 2 · Token postazioni Windows", tokenPath, "unica riga", "non aggiungere .txt", "3. Esegui di nuovo"} {
					if !strings.Contains(stderr.String(), want) {
						t.Fatalf("missing terminal guidance %q: %s", want, stderr.String())
					}
				}
			} else if strings.Contains(stderr.String(), "Per configurare il token") {
				t.Fatal("missing-token guide shown for a malformed token")
			}
			data, err = os.ReadFile(filepath.Join(dir, "companion.jsonl"))
			var entry map[string]any
			if err != nil || json.Unmarshal(data, &entry) != nil || entry["level"] != "ERROR" || entry["msg"] != "startup_failed" || entry["code"] != trial.code || strings.Contains(string(data), "NEVER_LOG_ME") || strings.Contains(string(data), "custom.token") {
				t.Fatal("missing or unsafe startup log")
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatal("an invalid token permitted a network request")
	}
}

func TestPublicCLI(t *testing.T) {
	if gui, err := parseCLI(nil); gui || err != nil {
		t.Fatal("bare executable did not select foreground worker")
	}
	if gui, err := parseCLI([]string{"-gui"}); !gui || err != nil {
		t.Fatal("native GUI argument rejected")
	}
	for _, args := range [][]string{{"-demo"}, {"-verify-standby"}, {"-uia-license"}, {"-config", "x"}, {"-version"}, {"-launch"}, {"-check"}, {"-import-release", "x"}, {"-list-releases"}, {"-select-release", "x"}, {"-rollback-release"}, {"--gui"}, {"-GUI"}, {"-gui=true"}, {"-gui", "-gui"}, {"-gui", "x"}, {"-h"}, {"--help"}, {"--"}, {"x"}} {
		if _, err := parseCLI(args); err == nil {
			t.Fatalf("accepted unsupported arguments: %q", args)
		}
	}
}

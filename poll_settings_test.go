package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestPollOverrideAndLogs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, pollSettingsFile)
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	p := livePoll{dir: dir, base: pollDefault, interval: pollDefault}
	p.refresh(log)
	if p.interval != pollDefault || logs.Len() != 0 {
		t.Fatal("missing override is not an error")
	}
	if err := savePollOverride(dir, pollMin); err != nil {
		t.Fatal(err)
	}
	p.refresh(log)
	if p.interval != pollMin {
		t.Fatalf("wanted minimum, got %s", p.interval)
	}
	if err := savePollOverride(dir, pollMax+pollStep); !errors.Is(err, errPollRange) {
		t.Fatalf("out of range write accepted: %v", err)
	}
	for _, raw := range []string{`{"poll_seconds":99}`, `{"poll_seconds":1.25}`, `{"poll_seconds":null}`, `{"poll_seconds":1} {}`, `{"poll_seconds":1,"origin":"NEVER_LOG_ME"}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadPollOverride(dir); err == nil {
			t.Fatal("accepted invalid override")
		}
	}
	p.refresh(log)
	p.refresh(log)
	if p.interval != pollMin || strings.Count(logs.String(), "poll_interval_rejected") != 1 {
		t.Fatal("invalid setting must preserve the last good value and warn once")
	}
	if err := savePollOverride(dir, pollMax); err != nil {
		t.Fatal(err)
	}
	p.refresh(log)
	if p.interval != pollMax || !strings.Contains(logs.String(), "poll_interval_recovered") {
		t.Fatal("valid replacement was not loaded")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	p.refresh(log)
	if p.interval != pollDefault || strings.Contains(logs.String(), "NEVER_LOG_ME") {
		t.Fatal("fallback or log redaction failed")
	}
	if !strings.Contains(logs.String(), `"previous_ms":10000,"poll_ms":500`) || !strings.Contains(logs.String(), `"previous_ms":500,"poll_ms":30000`) {
		t.Fatalf("missing structured duration fields: %s", &logs)
	}
}

func TestPollLoopReschedulesWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var logs bytes.Buffer
		w := worker{cfg: config{dir: dir, poll: pollMax}, log: slog.New(slog.NewJSONHandler(&logs, nil))}
		cycles := make(chan time.Time, 10)
		go w.runPollLoop(ctx, func(context.Context) error { cycles <- time.Now(); return nil })
		origin := <-cycles
		synctest.Wait()
		if err := savePollOverride(dir, pollMin); err != nil {
			t.Fatal(err)
		}
		if elapsed := (<-cycles).Sub(origin); elapsed != pollMin {
			t.Fatalf("shortened interval did not reschedule current wait: %s", elapsed)
		}
		if err := savePollOverride(dir, pollMax); err != nil {
			t.Fatal(err)
		}
		if elapsed := (<-cycles).Sub(origin); elapsed != pollMin+pollMax {
			t.Fatalf("increased interval did not reschedule current wait: %s", elapsed)
		}
		cancel()
		synctest.Wait()
		if strings.Count(logs.String(), "poll_interval_changed") != 2 || !strings.Contains(logs.String(), "poll_interval_active") {
			t.Fatalf("unexpected poll logs: %s", &logs)
		}
	})
}

func TestPollLoopKeepsExistingBackoff(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var logs bytes.Buffer
		w := worker{cfg: config{dir: dir, poll: pollDefault}, log: slog.New(slog.NewJSONHandler(&logs, nil))}
		cycles := make(chan time.Time, 10)
		calls := 0
		go w.runPollLoop(ctx, func(context.Context) error {
			calls++
			cycles <- time.Now()
			if calls == 1 {
				return errors.New("network_test")
			}
			return nil
		})
		start := <-cycles
		synctest.Wait()
		if err := savePollOverride(dir, pollMin); err != nil {
			t.Fatal(err)
		}
		second := <-cycles
		if elapsed := second.Sub(start); elapsed != 2*pollDefault {
			t.Fatalf("retry happened before the preexisting backoff elapsed: %s", elapsed)
		}
		if elapsed := (<-cycles).Sub(second); elapsed != pollMin {
			t.Fatalf("healthy interval was not restored: %s", elapsed)
		}
		cancel()
		synctest.Wait()
		if !strings.Contains(logs.String(), `"retry_ms":20000`) {
			t.Fatal("missing retry interval in logs")
		}
	})
}

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

const (
	pollSettingsFile = "poll-settings.json"
	pollStep         = 500 * time.Millisecond
	pollMin          = pollStep
	pollMax          = 30 * time.Second
	pollDefault      = 10 * time.Second
	pollReload       = 200 * time.Millisecond
)

var errPollRange = errors.New("poll_seconds_out_of_range")

func pollDuration(seconds float64) (time.Duration, error) {
	if !(seconds >= pollMin.Seconds() && seconds <= pollMax.Seconds()) {
		return 0, errPollRange
	}
	steps := seconds / pollStep.Seconds()
	if steps != float64(int(steps)) {
		return 0, errPollRange
	}
	return time.Duration(steps) * pollStep, nil
}

type pollSettings struct {
	Seconds float64 `json:"poll_seconds"`
}

func loadPollOverride(dir string) (time.Duration, error) {
	data, err := readSmall(filepath.Join(dir, pollSettingsFile), 512)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, errors.New("poll_settings_read")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var v pollSettings
	if d.Decode(&v) != nil || d.Decode(new(any)) != io.EOF {
		return 0, errors.New("poll_settings_json")
	}
	return pollDuration(v.Seconds)
}

func savePollOverride(dir string, interval time.Duration) error {
	if _, err := pollDuration(interval.Seconds()); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("poll_settings_write")
	}
	// File replacement can briefly contend with a reader on Windows. Never
	// truncate the current value or rewrite the station configuration.
	for attempt := 0; attempt < 3; attempt++ {
		if atomicJSON(dir, pollSettingsFile, pollSettings{Seconds: interval.Seconds()}) == nil {
			return nil
		}
		if attempt < 2 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	return errors.New("poll_settings_write")
}

type livePoll struct {
	dir            string
	base, interval time.Duration
	lastError      string
}

// Read only the polling override. Credentials, station mode and origin remain
// fixed until restart. The last good interval survives a damaged override.
func (p *livePoll) refresh(log *slog.Logger) {
	next, err := loadPollOverride(p.dir)
	if err != nil {
		if p.lastError != err.Error() {
			p.lastError = err.Error()
			log.Warn("poll_interval_rejected", "code", p.lastError, "poll_ms", p.interval.Milliseconds())
		}
		return
	}
	source := "companion_config"
	if next == 0 {
		next = p.base
	} else {
		source = "local_override"
	}
	if p.lastError != "" {
		p.lastError = ""
		log.Info("poll_interval_recovered", "poll_ms", next.Milliseconds(), "source", source)
	}
	if next != p.interval {
		log.Info("poll_interval_changed", "previous_ms", p.interval.Milliseconds(), "poll_ms", next.Milliseconds(), "source", source)
		p.interval = next
	}
}

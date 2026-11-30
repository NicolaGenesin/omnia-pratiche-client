//go:build demo_fill

package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestDemoLog(t *testing.T) *demoLog {
	t.Helper()
	l, err := startDemoLog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func readTestDemoLog(t *testing.T, log *demoLog) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(log.dir, demoLogName))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDemoLogTimestampBoundAndPrivacy(t *testing.T) {
	l := newTestDemoLog(t)
	text := readTestDemoLog(t, l)
	timestamp, _, _ := strings.Cut(text, " ")
	if _, err := time.Parse(time.RFC3339Nano, timestamp); err != nil || !strings.Contains(text, "[startup]") {
		t.Fatalf("missing persistent timestamped startup record: %q", text)
	}
	const private = "om2_PRIVATE-VIN\nC:\\private\\helper.exe"
	if err := l.record(demoEvent(private)); err == nil {
		t.Fatal("accepted raw diagnostic text")
	}
	l.networkError(errors.New(private))
	if text = readTestDemoLog(t, l); strings.Contains(text, private) || !strings.Contains(text, "[dashboard_invalid_reply]") {
		t.Fatal("untrusted error spread to log or diagnostic missing")
	}
	path := filepath.Join(l.dir, demoLogName)
	previous := filepath.Join(l.dir, demoLogPrevious)
	for range 2 {
		if err := os.Truncate(path, demoLogLimit); err != nil {
			t.Fatal(err)
		}
		if err := l.record("consent_declined"); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{path, previous} {
			if info, err := os.Stat(p); err != nil || info.Size() > demoLogLimit {
				t.Fatalf("log not bounded: %v", err)
			}
		}
	}
	if text := readTestDemoLog(t, l); !strings.Contains(text, "[consent_declined]") || strings.Contains(text, "[startup]") {
		t.Fatal("rotation did not preserve the current event in a new log")
	}
}

func TestDemoListenV3Allowlist(t *testing.T) {
	const private = "station-token-or-form-value"
	allowed := strings.Fields("starting waiting_dashboard checking_window inventory_failed window_not_found window_ambiguous window_unavailable snapshot_failed wrong_form standby_unverified field_unavailable field_unreadable field_not_empty ready_to_claim preflight_timeout")
	var mu sync.Mutex
	var received []string
	reply := `{"ok":true,"state":"queued","field":"brand"}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil || len(body) != 2 || body["action"] != "demo_listen_v3" {
			t.Error("invalid listen wire shape")
		}
		mu.Lock()
		received = append(received, body["phase"])
		_, _ = w.Write([]byte(reply))
		mu.Unlock()
	}))
	defer s.Close()
	setReply := func(value string) { mu.Lock(); reply = value; mu.Unlock() }
	q := demoQueue{s.URL, "om2_" + strings.Repeat("q", 43), demoHTTP()}
	for _, phase := range allowed {
		if state, field, err := q.listen(demoPhase(phase)); err != nil || state != "queued" || field != "brand" {
			t.Fatalf("phase %s: unexpected listen reply: %v", phase, err)
		}
		if _, ok := demoLogMessages[demoEvent(phase)]; !ok {
			t.Errorf("no local diagnostics for %s", phase)
		}
	}
	for _, phase := range []demoPhase{"", "ready_to_claim\n", "writing", demoPhase(private)} {
		if state, field, err := q.listen(phase); err == nil || state != "" || field != "" || strings.Contains(err.Error(), private) {
			t.Fatal("phase validation did not fail closed")
		}
	}
	mu.Lock()
	match := reflect.DeepEqual(received, allowed)
	mu.Unlock()
	if !match {
		t.Fatal("unexpected phases received")
	}
	for _, bad := range []string{
		`{"ok":true,"state":"queued","field":"` + private + `"}`,
		`{"ok":true,"state":"` + private + `","field":"vin"}`,
		`{"ok":false,"state":"queued","field":"brand"}`,
		`{"ok":true,"state":"queued"}`,
		`{"ok":true,"state":"queued","field":"vin"} {}`,
	} {
		setReply(bad)
		if state, field, err := q.listen(phaseStarting); err == nil || state != "" || field != "" || strings.Contains(err.Error(), private) {
			t.Fatal("reply validation did not fail closed")
		}
	}
	setReply(`{"ok":true,"state":"none","field":"` + private + `"}`)
	if state, field, err := q.listen(phaseStarting); err != nil || state != "none" || field != "" {
		t.Fatal("none leaked an untrusted field")
	}
}

func TestDemoListenV3DroppedResponse(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte(`{"ok":`))
	}))
	defer s.Close()
	q := demoQueue{s.URL, "om2_" + strings.Repeat("z", 43), demoHTTP()}
	if state, field, err := q.listen(phaseStarting); state != "" || field != "" || !errors.Is(err, errDemoUnreachable) {
		t.Fatal("incomplete reply was not treated as dropped transport")
	}
}

func TestDemoListenerProgressAndFreshReadinessAfterDrop(t *testing.T) {
	log := newTestDemoLog(t)
	clock := time.Now()
	var phases []demoPhase
	var probes, claims int
	listen := func(p demoPhase) (string, string, error) {
		phases = append(phases, p)
		switch len(phases) {
		case 1, 2:
			return "prepared", "vin", nil
		case 7:
			return "", "", errDemoUnreachable
		default:
			return "queued", "vin", nil
		}
	}
	probe := func(field string) (func() string, demoPhase) {
		if field != "vin" {
			t.Fatal("unexpected field")
		}
		probes++
		if probes <= 2 {
			return nil, phaseStandbyUnverified
		}
		return func() string { claims++; return "claimed" }, ""
	}
	out := listenDemo(log, listen, probe, func() time.Time { return clock }, func(d time.Duration) { clock = clock.Add(d) })
	want := []demoPhase{phaseStarting, phaseWaitingDashboard, phaseWaitingDashboard, phaseCheckingWindow, phaseStandbyUnverified, phaseStandbyUnverified, phaseReadyToClaim, phaseCheckingWindow, phaseReadyToClaim}
	if out != "claimed" || claims != 1 || probes != 4 || !reflect.DeepEqual(phases, want) {
		t.Fatalf("unexpected protocol progress: %v, claims=%d, probes=%d", phases, claims, probes)
	}
	text := readTestDemoLog(t, log)
	if strings.Count(text, "[standby_unverified]") != 1 || !strings.Contains(text, "[dashboard_unreachable]") || !strings.Contains(text, "[listen_recovered]") {
		t.Fatal("phase transition or network diagnostics missing")
	}
}

func TestDemoListenerNeverClaimsAfterPreflightDeadline(t *testing.T) {
	log := newTestDemoLog(t)
	clock := time.Now()
	var phases []demoPhase
	listen := func(p demoPhase) (string, string, error) {
		phases = append(phases, p)
		return "queued", "brand", nil
	}
	probe := func(string) (func() string, demoPhase) {
		clock = clock.Add(76 * time.Second)
		return func() string { t.Fatal("claimed after preflight deadline"); return "" }, ""
	}
	out := listenDemo(log, listen, probe, func() time.Time { return clock }, func(d time.Duration) { clock = clock.Add(d) })
	if !strings.HasPrefix(out, "Job non ritirato") || !reflect.DeepEqual(phases, []demoPhase{phaseStarting, phaseCheckingWindow, phasePreflightTimeout}) {
		t.Fatalf("timeout not reported: %s %v", out, phases)
	}
}

func TestDemoListenerDoesNotProceedWhenLogUnavailable(t *testing.T) {
	log := newTestDemoLog(t)
	path := filepath.Join(log.dir, demoLogName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	out := listenDemo(log, func(demoPhase) (string, string, error) {
		t.Fatal("unlogged listener request attempted")
		return "", "", nil
	}, nil, time.Now, nil)
	if !strings.Contains(out, "log locale") {
		t.Fatal("missing actionable logging error")
	}
}

func TestDemoRecheckAbortCannotVerifyALaterValue(t *testing.T) {
	w, s := demoFixture()
	f := &demoFake{s: s, after: s, next: "Marca Fittizia", suppressWrite: true}
	var events []demoEvent
	_, outcome := fillDemoResult(f, w, demoJob{Brand: f.next}, func(e demoEvent) { events = append(events, e) })
	if outcome != "uncertain" || !reflect.DeepEqual(events, []demoEvent{"write_not_sent"}) || len(f.calls) != 3 {
		t.Fatalf("no-write path was misclassified: %s %v", outcome, events)
	}
}

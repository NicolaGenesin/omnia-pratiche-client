package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const diagnosticFixtureID = "675d2cc8-8607-4418-8ace-4d05a937b4ba"
const diagnosticFixtureToken = "om2_0123456789012345678901234567890123456789012"

var diagnosticTestOptions = diagnosticOptions{12 * time.Millisecond, 3 * time.Millisecond, 3 * time.Millisecond, 4 * time.Second, nil}

type diagnosticEvent struct {
	Action  string          `json:"action"`
	State   diagnosticState `json:"state"`
	ID      string          `json:"session_id"`
	Version string          `json:"version"`
	Chunk   diagnosticChunk `json:"-"`
}

func diagnosticFixture(t *testing.T, hook func(http.ResponseWriter, *http.Request, diagnosticEvent) bool) (api, <-chan diagnosticEvent) {
	t.Helper()
	events := make(chan diagnosticEvent, 512)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != apiPath || r.TLS == nil || r.Header.Get("Authorization") != "Bearer "+diagnosticFixtureToken || r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid station request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, diagnosticBodyLimit+1))
		var msg diagnosticEvent
		if err != nil || len(body) > diagnosticBodyLimit || json.Unmarshal(body, &msg) != nil {
			t.Error("invalid diagnostic request encoding or size")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		valid := false
		switch msg.Action {
		case "diag_open":
			valid = objectKeys(body, true, "action", "version") && msg.Version == version
		case "diag_tick":
			valid = objectKeys(body, true, "action", "session_id", "state")
			switch msg.State {
			case diagnosticReading, diagnosticReady, diagnosticIncomplete, diagnosticPaused:
			default:
				valid = false
			}
		case "diag_chunk":
			valid = objectKeys(body, true, "action", "session_id", "seq", "part", "total", "rows") && json.Unmarshal(body, &msg.Chunk) == nil && len(msg.Chunk.Rows) > 0 && len(msg.Chunk.Rows) <= diagnosticRowsPerPart
		case "diag_stop":
			valid = objectKeys(body, true, "action", "session_id")
		}
		if msg.Action != "diag_open" {
			valid = valid && msg.ID == diagnosticFixtureID
		}
		if !valid {
			t.Errorf("unexpected or malformed diagnostic action %q", msg.Action)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		events <- msg
		if hook != nil && hook(w, r, msg) {
			return
		}
		if msg.Action == "diag_open" {
			io.WriteString(w, `{"ok":true,"session_id":"`+diagnosticFixtureID+`"}`)
		} else {
			io.WriteString(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(srv.Close)
	h := httpClient()
	h.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	t.Cleanup(h.CloseIdleConnections)
	return api{srv.URL + apiPath, diagnosticFixtureToken, h}, events
}

func diagnosticExample(rowCount, role int) [][5]int {
	rows := make([][5]int, rowCount)
	rows[0] = [5]int{1, -2, 0, 0, 0}
	for i := 1; i < rowCount; i++ {
		rows[i] = [5]int{1, i - 2, role, 15, 127}
	}
	return rows
}

func takeDiagnostic[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("diagnostic fixture timed out")
		var zero T
		return zero
	}
}

func runDiagnosticFixture(t *testing.T, a api, cap diagnosticCapture, safe func() diagnosticEnd, opt diagnosticOptions) (context.CancelFunc, <-chan diagnosticResult) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	out := make(chan diagnosticResult, 1)
	go func() { out <- runDiagnostic(ctx, a, cap, safe, opt) }()
	return cancel, out
}

func expectDiagnosticAction(t *testing.T, events <-chan diagnosticEvent, action string, tickStates ...diagnosticState) diagnosticEvent {
	t.Helper()
	for {
		event := takeDiagnostic(t, events)
		if event.Action == action {
			return event
		}
		allowed := false
		for _, state := range tickStates {
			allowed = allowed || event.Action == "diag_tick" && event.State == state
		}
		if !allowed {
			t.Fatalf("expected %q, got %q with status %q", action, event.Action, event.State)
		}
	}
}

func expectDiagnosticTick(t *testing.T, events <-chan diagnosticEvent, target diagnosticState, transitional ...diagnosticState) {
	t.Helper()
	for {
		event := expectDiagnosticAction(t, events, "diag_tick")
		if event.State == target {
			return
		}
		allowed := false
		for _, state := range transitional {
			allowed = allowed || event.State == state
		}
		if !allowed {
			t.Fatalf("expected status %q, got %q", target, event.State)
		}
	}
}

func TestDiagnosticPartsBoundedAndOrdered(t *testing.T) {
	rows := diagnosticExample(diagnosticPartLimit*diagnosticRowsPerPart, 31)
	parts, err := diagnosticParts(diagnosticFixtureID, 1, rows)
	if err != nil || len(parts) != diagnosticPartLimit {
		t.Fatalf("parts=%d err=%v", len(parts), err)
	}
	offset := 0
	for i, p := range parts {
		var chunk diagnosticChunk
		if len(p) > diagnosticBodyLimit || json.Unmarshal(p, &chunk) != nil || chunk.Part != i || chunk.Total != len(parts) || chunk.Seq != 1 || len(chunk.Rows) != diagnosticRowsPerPart {
			t.Fatalf("incorrect part %d", i)
		}
		if next := offset + len(chunk.Rows); !reflect.DeepEqual(chunk.Rows, rows[offset:next]) {
			t.Fatalf("part %d altered rows", i)
		} else {
			offset = next
		}
	}
	for _, bad := range [][][5]int{
		nil, append(rows, [5]int{1, 0, 31, 15, 127}), {{1, -2, 0, 0, 1}}, {{1, -1, 0, 0, 0}},
		{{1, -2, 0, 0, 0}, {1, -1, 0, 0, 128}}, {{1, -2, 0, 0, 0}, {1, -1, 0, 0, 1}, {1, 1, 0, 0, 1}},
		{{1, -2, 0, 0, 0}, {3, -2, 0, 0, 0}}, {{1, -2, 922337203, 0, 0}},
	} {
		if _, err := diagnosticParts(diagnosticFixtureID, 1, bad); err == nil {
			t.Fatal("invalid graph could leave station")
		}
	}
}

func TestDiagnosticTLSIndependentStatusAndLatestChangeOnly(t *testing.T) {
	allowOpen := make(chan struct{})
	allowFirstPart := make(chan struct{})
	a, events := diagnosticFixture(t, func(w http.ResponseWriter, r *http.Request, e diagnosticEvent) bool {
		var gate <-chan struct{}
		if e.Action == "diag_open" {
			gate = allowOpen
		} else if e.Action == "diag_chunk" && e.Chunk.Seq == 1 && e.Chunk.Part == 0 {
			gate = allowFirstPart
		} else {
			return false
		}
		select {
		case <-gate:
			return false
		case <-r.Context().Done():
			return true
		}
	})
	type capture struct {
		rows  [][5]int
		state diagnosticState
	}
	captures := make(chan capture, 1)
	begins := make(chan struct{}, 20)
	var active atomic.Int32
	stop, done := runDiagnosticFixture(t, a, func(ctx context.Context) ([][5]int, string) {
		if active.Add(1) != 1 {
			t.Error("concurrent observations")
		}
		defer active.Add(-1)
		begins <- struct{}{}
		select {
		case next := <-captures:
			return next.rows, string(next.state)
		case <-ctx.Done():
			return nil, string(diagnosticPaused)
		}
	}, func() diagnosticEnd { return "" }, diagnosticTestOptions)
	_ = expectDiagnosticAction(t, events, "diag_open")
	select {
	case <-begins:
		t.Fatal("capture started before diag_open acknowledgement")
	case <-time.After(2 * diagnosticTestOptions.statusEvery):
	}
	close(allowOpen)
	expectDiagnosticTick(t, events, diagnosticReading)
	takeDiagnostic(t, begins)
	// The observation has not finished, but status keeps arriving.
	for i := 0; i < 3; i++ {
		expectDiagnosticTick(t, events, diagnosticReading)
	}
	first := diagnosticExample(97, 1)
	captures <- capture{first, diagnosticReady}
	part0 := expectDiagnosticAction(t, events, "diag_chunk", diagnosticReading).Chunk
	if part0.Seq != 1 || part0.Part != 0 || part0.Total != 2 || !reflect.DeepEqual(part0.Rows, first[:96]) {
		t.Fatal("unexpected first chunk")
	}
	takeDiagnostic(t, begins)
	captures <- capture{diagnosticExample(3, 2), diagnosticReady}
	takeDiagnostic(t, begins)
	latest := diagnosticExample(3, 3)
	captures <- capture{latest, diagnosticReady}
	takeDiagnostic(t, begins)
	for i := 0; i < 3; i++ {
		// No second upload and no ready status while the first ack is pending.
		expectDiagnosticTick(t, events, diagnosticReading)
	}
	close(allowFirstPart)
	part1 := expectDiagnosticAction(t, events, "diag_chunk", diagnosticReading).Chunk
	part2 := expectDiagnosticAction(t, events, "diag_chunk", diagnosticReading).Chunk
	if part1.Seq != 1 || part1.Part != 1 || part1.Total != 2 || !reflect.DeepEqual(part1.Rows, first[96:]) ||
		part2.Seq != 2 || part2.Part != 0 || part2.Total != 1 || !reflect.DeepEqual(part2.Rows, latest) {
		t.Fatal("not a contiguous upload of the first and latest snapshots")
	}
	expectDiagnosticTick(t, events, diagnosticReading, diagnosticReady)
	captures <- capture{append([][5]int(nil), latest...), diagnosticReady}
	takeDiagnostic(t, begins)
	for i := 0; i < 3; i++ {
		expectDiagnosticTick(t, events, diagnosticReading, diagnosticReady)
	}
	partial := append([][5]int(nil), latest...)
	partial[0][2] = 7 // changed window completeness, same nodes
	captures <- capture{partial, diagnosticIncomplete}
	revision := expectDiagnosticAction(t, events, "diag_chunk", diagnosticReading, diagnosticReady, diagnosticIncomplete).Chunk
	if revision.Seq != 3 || !reflect.DeepEqual(revision.Rows, partial) {
		t.Fatal("changed sanitized incomplete tree was lost")
	}
	expectDiagnosticTick(t, events, diagnosticReading, diagnosticIncomplete, diagnosticReady)
	takeDiagnostic(t, begins)
	captures <- capture{partial, diagnosticIncomplete}
	takeDiagnostic(t, begins)
	expectDiagnosticTick(t, events, diagnosticReading, diagnosticIncomplete)
	captures <- capture{latest, diagnosticPaused} // never upload any rows with paused
	takeDiagnostic(t, begins)
	expectDiagnosticTick(t, events, diagnosticReading, diagnosticPaused, diagnosticIncomplete)
	stop()
	if got := takeDiagnostic(t, done); got != (diagnosticResult{end: diagnosticStopped}) {
		t.Fatalf("stop result: %+v", got)
	}
	expectDiagnosticAction(t, events, "diag_stop", diagnosticReading, diagnosticPaused)
}

func TestDiagnosticMailboxMarksLaterCaptureReading(t *testing.T) {
	m := diagnosticMailbox{wake: make(chan struct{}, 1), state: diagnosticReading}
	m.publish(diagnosticExample(3, 1), string(diagnosticReady))
	m.acknowledged(m.pending())
	if got := m.status(); got != diagnosticReady {
		t.Fatal(got)
	}
	m.startCapture()
	if got := m.status(); got != diagnosticReading {
		t.Fatal(got)
	}
	m.publish(diagnosticExample(3, 1), string(diagnosticReady))
	if got := m.status(); got != diagnosticReady || m.pending() != nil {
		t.Fatal("unchanged capture should publish only status")
	}
}

func TestDiagnosticTLSFailureDoesNotRetry(t *testing.T) {
	for _, tc := range []struct {
		name, failureAction, response string
		lost, noPurge                 bool
	}{
		{"chunk rejection", "diag_chunk", "conflict", false, false},
		{"chunk ack lost", "diag_chunk", "", true, false},
		{"ambiguous chunk ack", "diag_chunk", `{"ok":false,"ok":true}`, false, false},
		{"initial tick rejected", "diag_tick", `{"ok":false}`, false, false},
		{"open ack lost", "diag_open", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, events := diagnosticFixture(t, func(w http.ResponseWriter, r *http.Request, e diagnosticEvent) bool {
				if e.Action != tc.failureAction {
					return false
				}
				if tc.lost {
					panic(http.ErrAbortHandler)
				}
				if tc.response == "conflict" {
					w.WriteHeader(http.StatusConflict)
				}
				io.WriteString(w, tc.response)
				return true
			})
			var captures atomic.Int32
			_, done := runDiagnosticFixture(t, a, func(context.Context) ([][5]int, string) {
				captures.Add(1)
				return diagnosticExample(97, 3), string(diagnosticReady)
			}, func() diagnosticEnd { return "" }, diagnosticTestOptions)
			if got := takeDiagnostic(t, done); got != (diagnosticResult{diagnosticFailed, tc.noPurge}) {
				t.Fatalf("failure result: %+v", got)
			}
			var actions []string
			for len(events) > 0 {
				e := <-events
				if e.Action != "diag_tick" || tc.failureAction == "diag_tick" {
					actions = append(actions, e.Action)
				}
			}
			want := map[string]string{"diag_chunk": "diag_open diag_chunk diag_stop", "diag_tick": "diag_open diag_tick diag_stop", "diag_open": "diag_open"}[tc.failureAction]
			if got := strings.Join(actions, " "); got != want {
				t.Fatalf("unexpected attempts: %s", got)
			}
			if tc.failureAction != "diag_chunk" && captures.Load() != 0 {
				t.Fatal("captured without successful session start")
			}
		})
	}
}

func TestDiagnosticTLSStopsMidPart(t *testing.T) {
	for _, end := range []diagnosticEnd{diagnosticStopped, diagnosticHalted, diagnosticLocked, diagnosticExpired} {
		t.Run(string(end), func(t *testing.T) {
			requestCanceled := make(chan struct{}, 1)
			a, events := diagnosticFixture(t, func(w http.ResponseWriter, r *http.Request, e diagnosticEvent) bool {
				if e.Action == "diag_chunk" {
					<-r.Context().Done()
					requestCanceled <- struct{}{}
					return true
				}
				return false
			})
			opt := diagnosticTestOptions
			if end == diagnosticExpired {
				opt.lifetime = 250 * time.Millisecond
			}
			var unsafe atomic.Bool
			stop, done := runDiagnosticFixture(t, a, func(context.Context) ([][5]int, string) {
				return diagnosticExample(97, 3), string(diagnosticReady)
			}, func() diagnosticEnd {
				if unsafe.Load() {
					return end
				}
				return ""
			}, opt)
			expectDiagnosticAction(t, events, "diag_open")
			expectDiagnosticAction(t, events, "diag_chunk", diagnosticReading)
			switch end {
			case diagnosticStopped:
				stop()
			case diagnosticHalted, diagnosticLocked:
				unsafe.Store(true)
			}
			if got := takeDiagnostic(t, done); got != (diagnosticResult{end: end}) {
				t.Fatalf("stop result: %+v", got)
			}
			takeDiagnostic(t, requestCanceled)
			expectDiagnosticAction(t, events, "diag_stop", diagnosticReading)
			if len(events) > 0 {
				t.Fatal("network activity after stop")
			}
		})
	}
}

func TestDiagnosticUnsafeBeforeStartIsOffline(t *testing.T) {
	a, events := diagnosticFixture(t, nil)
	_, done := runDiagnosticFixture(t, a, func(context.Context) ([][5]int, string) {
		t.Error("observed while HALT was already present")
		return nil, string(diagnosticPaused)
	}, func() diagnosticEnd { return diagnosticHalted }, diagnosticTestOptions)
	if got := takeDiagnostic(t, done); got != (diagnosticResult{end: diagnosticHalted}) {
		t.Fatalf("unsafe local start result: %+v", got)
	}
	if len(events) != 0 {
		t.Fatal("connected while HALT was already present")
	}
}

func TestDiagnosticStopRejectedIsNotReplayed(t *testing.T) {
	began := make(chan struct{}, 1)
	cleanup := make(chan struct{})
	defer func() {
		if cleanup != nil {
			close(cleanup)
		}
	}()
	a, events := diagnosticFixture(t, func(w http.ResponseWriter, _ *http.Request, e diagnosticEvent) bool {
		if e.Action != "diag_stop" {
			return false
		}
		w.WriteHeader(http.StatusBadGateway)
		return true
	})
	cleanupCapture := cleanup
	stop, done := runDiagnosticFixture(t, a, func(ctx context.Context) ([][5]int, string) {
		began <- struct{}{}
		<-ctx.Done()
		<-cleanupCapture
		return nil, string(diagnosticPaused)
	}, func() diagnosticEnd { return "" }, diagnosticTestOptions)
	expectDiagnosticAction(t, events, "diag_open")
	expectDiagnosticTick(t, events, diagnosticReading)
	takeDiagnostic(t, began)
	stop()
	expectDiagnosticAction(t, events, "diag_stop", diagnosticReading)
	select {
	case <-done:
		t.Fatal("local session released before the capture had cleaned up")
	default:
	}
	close(cleanup)
	cleanup = nil
	if got := takeDiagnostic(t, done); got != (diagnosticResult{diagnosticStopped, true}) {
		t.Fatalf("unconfirmed purge result: %+v", got)
	}
	if len(events) != 0 {
		t.Fatal("stop should not be replayed")
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"omnia-step2-client/internal/praticademo"
)

const testVIN = "ZZZ00000000000000"
const testPraticaLease = "a73514c0-9092-4778-9d6d-750af1492b27"

func testExpiry(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339Nano) }

type queueScenario struct {
	name, listen, claim, begin, expect         string
	stopPhase                                  string
	preClaim, beforeBegin, afterBegin          praticademo.Phase
	helperUnavailable, lockOnBegin             bool
	lockedBeforeUI, candidateChanged, timedOut bool
	haltAtWrite, cancelAfterWrite              bool
	writeMismatch, finishRejected              bool
	lastCheckLost                              bool
	want                                       []string
}

type fakePraticaUI struct {
	check  func() praticademo.Phase
	write  func(context.Context, string, func() bool) bool
	verify func(context.Context, string) bool
}

func (d fakePraticaUI) Select(context.Context) (praticademo.Draft, praticademo.Phase) { return d, "" }
func (d fakePraticaUI) Close()                                                        {}
func (d fakePraticaUI) CheckEmptyVIN(context.Context) praticademo.Phase               { return d.check() }
func (d fakePraticaUI) TrySetVIN(ctx context.Context, vin string, allowed func() bool) bool {
	return d.write(ctx, vin, allowed)
}
func (d fakePraticaUI) VerifyVIN(ctx context.Context, vin string) bool { return d.verify(ctx, vin) }

func TestPraticaQueueEndToEnd(t *testing.T) {
	const runID, requestID = 57, 9128 // explicitly not the retired fixed request
	const candidate = `{"run_id":57,"request_id":9128,"field":"vin"}`
	const checking, ready, writeReady = "report:checking_window", "report:ready_to_claim", "report:ready_to_write"
	prefix := []string{checking, "empty", ready, "claim"}
	trace := func(items ...string) []string { return append(append([]string{}, prefix...), items...) }
	for _, tc := range []queueScenario{
		{name: "verified", expect: "verified", want: trace("empty", "begin", "empty", writeReady, "write", "verify", "finish:verified")},
		{name: "readback after Ctrl+C", expect: "verified", cancelAfterWrite: true, want: trace("empty", "begin", "empty", writeReady, "write", "verify", "finish:verified")},
		{name: "lost finish acknowledgment", expect: "verified", finishRejected: true, want: trace("empty", "begin", "empty", writeReady, "write", "verify", "finish:verified")},
		{name: "existing VIN", preClaim: praticademo.FieldNotEmpty, want: []string{checking, "empty", "report:field_not_empty", "empty"}},
		{name: "preclaim deadline", preClaim: praticademo.FieldNotEmpty, timedOut: true, expect: "no_change", want: []string{checking, "empty", "report:field_not_empty", "report:preflight_timeout"}},
		{name: "same run changed request", preClaim: praticademo.FieldNotEmpty, candidateChanged: true, expect: "no_change", want: []string{checking, "empty", "report:field_not_empty"}},
		{name: "no interactive desktop", lockedBeforeUI: true, want: []string{checking, "report:local_unavailable"}},
		{name: "embedded helper unavailable", helperUnavailable: true, want: []string{checking, "report:helper_unavailable"}},
		{name: "stop before discovery", stopPhase: "checking_window", expect: "no_change", want: []string{checking}},
		{name: "stop before claim", stopPhase: "ready_to_claim", expect: "no_change", want: []string{checking, "empty", ready}},
		{name: "claim race", claim: "empty", expect: "no_change", want: prefix},
		{name: "lost claim reply", claim: "drop", expect: "no_change", want: prefix},
		{name: "different run", claim: "different run", expect: "no_change", want: prefix},
		{name: "different request", claim: "different request", expect: "no_change", want: prefix},
		{name: "malformed VIN", claim: "bad VIN", expect: "no_change", want: prefix},
		{name: "bad claim expiry", claim: "bad expiry", expect: "no_change", want: prefix},
		{name: "window changed before begin", beforeBegin: praticademo.WindowUnavailable, expect: "no_change", want: trace("empty", "finish:no_change")},
		{name: "stop between claim and begin", begin: "deny", expect: "no_change", want: trace("empty", "begin", "finish:no_change")},
		{name: "lost begin acknowledgment", begin: "drop", expect: "no_change", want: trace("empty", "begin", "finish:no_change")},
		{name: "duplicate begin acknowledgment", begin: "duplicate", expect: "no_change", want: trace("empty", "begin", "finish:no_change")},
		{name: "already expired begin", begin: "expired", expect: "no_change", want: trace("empty", "begin", "finish:no_change")},
		{name: "too little write budget", begin: "short", expect: "no_change", want: trace("empty", "begin", "empty", "finish:no_change")},
		{name: "Standby changed after begin", afterBegin: praticademo.StandbyUnverified, expect: "no_change", want: trace("empty", "begin", "empty", "finish:no_change")},
		{name: "desktop locked after begin", lockOnBegin: true, expect: "no_change", want: trace("empty", "begin", "finish:no_change")},
		{name: "stop during final preflight after begin", stopPhase: "ready_to_write", expect: "no_change", want: trace("empty", "begin", "empty", writeReady, "finish:no_change")},
		{name: "last stop acknowledgment lost", lastCheckLost: true, expect: "no_change", want: trace("empty", "begin", "empty", writeReady, "finish:no_change")},
		{name: "HALT just before spawn", haltAtWrite: true, expect: "no_change", want: trace("empty", "begin", "empty", writeReady, "finish:no_change")},
		{name: "unconfirmed no-invocation finish", haltAtWrite: true, finishRejected: true, expect: "no_change", want: trace("empty", "begin", "empty", writeReady, "finish:no_change")},
		{name: "wrong readback", writeMismatch: true, expect: "uncertain", want: trace("empty", "begin", "empty", writeReady, "write", "verify", "finish:uncertain")},
		{name: "malformed candidate", listen: `{"run_id":57,"request_id":9128,"field":"brand"}`},
		{name: "unsafe candidate ID", listen: `{"run_id":9007199254740992,"request_id":9128,"field":"vin"}`},
		{name: "duplicate candidate value", listen: `{"run_id":57,"request_id":1,"request_id":9128,"field":"vin"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var events []string
			var nListen, nCheck, nWrite int
			locked := tc.lockedBeforeUI
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			send := func(w http.ResponseWriter, str string) { _, _ = fmt.Fprint(w, str) }
			drop := func(w http.ResponseWriter) { w.Header().Set("Content-Length", "100"); send(w, `{"ok":`) }
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Method != http.MethodPost || r.URL.Path != apiPath || r.Header.Get("Authorization") != "Bearer "+testStationToken || r.Header.Get("Content-Type") != "application/json" {
					t.Error("invalid HTTP request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var msg map[string]json.RawMessage
				if json.NewDecoder(r.Body).Decode(&msg) != nil {
					t.Error("invalid JSON")
					return
				}
				get := func(k string) string { var v string; _ = json.Unmarshal(msg[k], &v); return v }
				act := get("action")
				if act != "pratica_listen" && string(msg["run_id"]) != "57" {
					t.Error("wrong run ID")
				}
				wantKeys := map[string]int{"pratica_listen": 2, "pratica_report": 3, "pratica_claim": 2, "pratica_begin": 3, "pratica_finish": 4}
				if len(msg) != wantKeys[act] {
					t.Error("unexpected request shape")
				}
				switch act {
				case "pratica_listen":
					if get("version") != version {
						t.Error("sent wrong running version")
					}
					nListen++
					job := candidate
					if nListen == 1 {
						job = "null"
					} else if nListen > 2 && tc.candidateChanged {
						job = strings.Replace(candidate, "9128", "9129", 1)
					} else if tc.listen != "" {
						job = tc.listen
					}
					send(w, `{"ok":true,"job":`+job+`}`)
				case "pratica_report":
					p := get("phase")
					events = append(events, "report:"+p)
					if tc.lastCheckLost && p == "ready_to_write" {
						drop(w)
						return
					}
					send(w, fmt.Sprintf(`{"ok":true,"active":%t}`, p != tc.stopPhase))
				case "pratica_claim":
					events = append(events, "claim")
					if tc.claim == "empty" {
						send(w, `{"job":null}`)
						return
					}
					if tc.claim == "drop" {
						drop(w)
						return
					}
					run, request, vin, expiry := runID, requestID, testVIN, testExpiry(90*time.Second)
					switch tc.claim {
					case "different run":
						run++
					case "different request":
						request++
					case "bad VIN":
						vin = "not-a-vin"
					case "bad expiry":
						expiry = time.Now().In(time.FixedZone("non-UTC", 3600)).Add(90 * time.Second).Format(time.RFC3339Nano)
					}
					send(w, fmt.Sprintf(`{"job":{"run_id":%d,"request_id":%d,"field":"vin","case_type":"passaggio_proprieta","vin":%q,"lease_token":%q,"expires_at":%q}}`, run, request, vin, testPraticaLease, expiry))
				case "pratica_begin":
					events = append(events, "begin")
					if get("lease_token") != testPraticaLease {
						t.Error("wrong begin token")
					}
					locked = tc.lockOnBegin
					expiry := testExpiry(time.Minute)
					switch tc.begin {
					case "deny":
						w.WriteHeader(http.StatusConflict)
						return
					case "drop":
						drop(w)
						return
					case "duplicate":
						send(w, fmt.Sprintf(`{"ok":false,"ok":true,"expires_at":%q}`, expiry))
						return
					case "expired":
						expiry = testExpiry(-time.Second)
					case "short":
						expiry = testExpiry(3 * time.Second)
					}
					send(w, fmt.Sprintf(`{"ok":true,"expires_at":%q}`, expiry))
				case "pratica_finish":
					if get("lease_token") != testPraticaLease {
						t.Error("wrong finish token")
					}
					events = append(events, "finish:"+get("outcome"))
					if tc.finishRejected {
						drop(w)
						return
					}
					send(w, `{"ok":true}`)
				default:
					t.Error("unexpected action")
				}
			}))
			defer srv.Close()
			ui := fakePraticaUI{
				check: func() praticademo.Phase {
					mu.Lock()
					defer mu.Unlock()
					events = append(events, "empty")
					nCheck++
					if tc.preClaim != "" {
						return tc.preClaim
					}
					return map[int]praticademo.Phase{2: tc.beforeBegin, 3: tc.afterBegin}[nCheck]
				},
				write: func(ctx context.Context, value string, permit func() bool) bool {
					if tc.haltAtWrite {
						if err := os.WriteFile(filepath.Join(dir, "HALT"), nil, 0600); err != nil {
							t.Fatal(err)
						}
					}
					if !permit() {
						return false
					}
					mu.Lock()
					defer mu.Unlock()
					if ctx.Err() != nil || nWrite != 0 || value != testVIN {
						t.Error("invalid write invocation")
					}
					nWrite++
					events = append(events, "write")
					if tc.cancelAfterWrite {
						cancel()
					}
					return true
				},
				verify: func(ctx context.Context, value string) bool {
					mu.Lock()
					defer mu.Unlock()
					if ctx.Err() != nil || nWrite != 1 || value != testVIN {
						t.Error("invalid readback")
					}
					events = append(events, "verify")
					return !tc.writeMismatch
				},
			}
			var out bytes.Buffer
			p := praticaListener{
				api:   api{srv.URL + apiPath, testStationToken, srv.Client()},
				log:   slog.New(slog.NewTextHandler(&out, nil)),
				seen:  make(map[int64]*praticaAttempt),
				guard: func() bool { mu.Lock(); defer mu.Unlock(); return !locked && !halted(dir) },
				openUI: func() (praticademo.UI, error) {
					if tc.helperUnavailable {
						return nil, errors.New("test helper unavailable")
					}
					return ui, nil
				},
			}
			if err := p.tick(ctx); err != nil || len(p.seen) != 0 || p.ui != nil {
				t.Fatal("idle listener accessed the UI or queued work")
			}
			_ = p.tick(ctx)
			if tc.timedOut {
				p.seen[runID].until = time.Now().Add(-time.Second)
			}
			// Simulate even a stale listen returning the same job after a terminal
			// result, timeout, lost response or stop; there must be no second claim.
			_ = p.tick(context.Background())
			mu.Lock()
			got := append([]string(nil), events...)
			mu.Unlock()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("flow = %v, want %v\n%s", got, tc.want, out.String())
			}
			text := out.String()
			for _, secret := range []string{testVIN, testPraticaLease, testStationToken, "not-a-vin"} {
				if strings.Contains(text, secret) {
					t.Fatal("private value leaked to console")
				}
			}
			if tc.listen == "" && (!strings.Contains(text, "request_id=9128") || !strings.Contains(text, "time=")) {
				t.Fatal("missing timestamp and recognized request ID")
			}
			if tc.expect != "" && !strings.Contains(text, "outcome="+tc.expect) {
				t.Fatalf("missing outcome %q: %s", tc.expect, text)
			}
			if tc.finishRejected && !strings.Contains(text, "dashboard_confirmed=false") {
				t.Fatal("lost finish acknowledgment ignored")
			}
		})
	}
}

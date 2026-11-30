package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testStationToken = "om2_ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmno_-"
const testLeaseToken = "926ecc8e-41e4-4b0f-9fdb-90b15bfda491"

func testJob(kind string, expires time.Time) map[string]any {
	return map[string]any{"job": map[string]any{
		"id": int64(27), "source_job_id": 9821, "kind": kind, "lease_token": testLeaseToken,
		"lease_expires_at": expires, "payload": map[string]any{"scenario": "connectivity"},
	}}
}

func TestWorker(t *testing.T) {
	for _, tc := range []struct {
		name          string
		mode          string
		session       string
		agentFail     bool
		preHalt       bool
		haltAfter     string
		lockAfter     string
		kind          string
		stale         string
		expired       bool
		shortRenewal  bool
		unsafePayload bool
		want          []string
		wantErr       error
	}{
		{name: "synthetic", want: []string{"heartbeat:ready:none", "claim", "renew", "heartbeat:busy:none", "event:started", "event:preflight_ok", "event:simulated", "event:finished", "complete:simulated:simulated"}},
		{name: "monitor", mode: "monitor", want: []string{"heartbeat:unavailable:pratica_unavailable"}},
		{name: "locked", session: "session_locked", want: []string{"heartbeat:unavailable:session_locked"}},
		{name: "noninteractive", session: "session_unavailable", want: []string{"heartbeat:unavailable:session_unavailable"}},
		{name: "agent_failure", agentFail: true, want: []string{"heartbeat:unavailable:agent_unavailable"}},
		{name: "halt_before_claim", preHalt: true, want: []string{"heartbeat:unavailable:configuration"}},
		{name: "halt_during_heartbeat", haltAfter: "heartbeat:ready:none", want: []string{"heartbeat:ready:none"}},
		{name: "halt_during_job", haltAfter: "event:started", want: []string{"heartbeat:ready:none", "claim", "renew", "heartbeat:busy:none", "event:started"}, wantErr: errors.New("halted")},
		{name: "lock_after_claim", lockAfter: "claim", want: []string{"heartbeat:ready:none", "claim"}, wantErr: errors.New("session_locked")},
		{name: "reject_non_synthetic", kind: "real", want: []string{"heartbeat:ready:none", "claim"}, wantErr: errResponse},
		{name: "reject_payload_args", unsafePayload: true, want: []string{"heartbeat:ready:none", "claim"}, wantErr: errResponse},
		{name: "stale_renewal", stale: "renew", want: []string{"heartbeat:ready:none", "claim", "renew"}, wantErr: errStale},
		{name: "stale_event", stale: "event:preflight_ok", want: []string{"heartbeat:ready:none", "claim", "renew", "heartbeat:busy:none", "event:started", "event:preflight_ok"}, wantErr: errStale},
		{name: "stale_complete", stale: "complete:simulated:simulated", want: []string{"heartbeat:ready:none", "claim", "renew", "heartbeat:busy:none", "event:started", "event:preflight_ok", "event:simulated", "event:finished", "complete:simulated:simulated"}, wantErr: errStale},
		{name: "expired_claim", expired: true, want: []string{"heartbeat:ready:none", "claim"}, wantErr: errLeaseBudget},
		{name: "short_renewal", shortRenewal: true, want: []string{"heartbeat:ready:none", "claim", "renew"}, wantErr: errLeaseBudget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type trace struct {
				tags   []string
				locked bool
			}
			dir := t.TempDir()
			halt := func() {
				if err := os.WriteFile(filepath.Join(dir, "HALT"), nil, 0600); err != nil {
					t.Error(err)
				}
			}
			if tc.preHalt {
				halt()
			}
			mode := tc.mode
			if mode == "" {
				mode = "synthetic"
			}
			kind := tc.kind
			if kind == "" {
				kind = "synthetic"
			}
			traces := make(chan trace, 32)
			expires := time.Now().Add(30 * time.Second)
			if tc.expired {
				expires = time.Now().Add(-time.Second)
			}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != apiPath || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+testStationToken || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected protocol headers or route")
					w.WriteHeader(400)
					return
				}
				var req map[string]any
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				action, _ := req["action"].(string)
				tag := action
				wantFields := 0
				switch action {
				case "claim":
					wantFields = 1
				case "heartbeat":
					wantFields = 4
					if req["version"] != version {
						t.Error("wrong heartbeat version")
					}
					tag += ":" + req["state"].(string) + ":" + req["reason"].(string)
				case "renew":
					wantFields = 3
				case "event":
					wantFields = 4
					tag += ":" + req["code"].(string)
				case "complete":
					wantFields = 5
					tag += ":" + req["outcome"].(string) + ":" + req["code"].(string)
				default:
					t.Errorf("unexpected action")
				}
				if wantFields != len(req) {
					t.Error("unexpected request fields")
				}
				if action != "heartbeat" && action != "claim" && (req["id"] != float64(27) || req["lease_token"] != testLeaseToken) {
					t.Error("incorrect job identity")
				}
				if tc.haltAfter == tag {
					halt()
				}
				traces <- trace{[]string{tag}, tc.lockAfter == tag}
				if tc.stale == tag {
					w.WriteHeader(409)
					io.WriteString(w, "fake-sensitive-marker")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch action {
				case "claim":
					body := testJob(kind, expires)
					if tc.unsafePayload {
						body["job"].(map[string]any)["payload"] = map[string]any{"scenario": "connectivity", "args": []string{"--screenshot", "fake-sensitive-marker"}}
					}
					json.NewEncoder(w).Encode(body)
				case "renew":
					renew := time.Now().Add(50 * time.Second)
					if tc.shortRenewal {
						renew = time.Now().Add(time.Second)
					}
					json.NewEncoder(w).Encode(map[string]any{"ok": true, "lease_expires_at": renew})
				default:
					io.WriteString(w, `{"ok":true}`)
				}
			}))
			defer server.Close()
			var tags []string
			var locked bool
			collect := func() {
				for {
					select {
					case tr := <-traces:
						tags = append(tags, tr.tags...)
						locked = locked || tr.locked
					default:
						return
					}
				}
			}
			var logs strings.Builder
			cfg := config{dir: dir, fileConfig: fileConfig{Mode: mode}}
			if tc.agentFail {
				cfg.AgentDesktop = "/injected-test-only"
			}
			log := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{
				Level: slog.LevelDebug,
				ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
					// Fractional seconds can coincidentally contain a private numeric fixture ID.
					if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
						return slog.Attr{}
					}
					return a
				},
			}))
			w := worker{cfg: cfg, api: api{server.URL + apiPath, testStationToken, server.Client()}, log: log, session: func() string {
				collect()
				if locked {
					return "session_locked"
				}
				if tc.session != "" {
					return tc.session
				}
				return "none"
			}, probe: func(context.Context, string) bool { return !tc.agentFail }}
			err := w.tick(context.Background())
			if (err == nil) != (tc.wantErr == nil) || (err != nil && err.Error() != tc.wantErr.Error()) {
				t.Errorf("tick: got %v; want %v", err, tc.wantErr)
			}
			collect()
			if !reflect.DeepEqual(tags, tc.want) {
				t.Errorf("got %v; want %v", tags, tc.want)
			}
			for _, marker := range []string{"fake-sensitive-marker", testStationToken, testLeaseToken, "9821", "--screenshot"} {
				if strings.Contains(logs.String(), marker) {
					t.Error("log contains private data")
				}
			}
			if tc.name == "synthetic" && (!strings.Contains(logs.String(), `"msg":"job_completed"`) || !strings.Contains(logs.String(), `"job_id":27`) || !w.holdUntil.IsZero()) {
				t.Error("missing completion log or retained lease")
			}
			if tc.stale != "" && !w.holdUntil.IsZero() {
				t.Error("stale lease not released")
			}
		})
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	leaked := make(chan bool, 1)
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked <- true }))
	defer target.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	c := httpClient()
	c.Transport = server.Client().Transport // trust the local fixture's certificate
	a := api{server.URL + apiPath, testStationToken, c}
	if err := a.heartbeat(context.Background(), "ready", "none"); err == nil || err.Error() != "http_307" {
		t.Fatalf("expected 307; got %v", err)
	}
	select {
	case <-leaked:
		t.Fatal("followed redirect")
	default:
	}
}

func TestUncertainCompletionHoldsKnownLease(t *testing.T) {
	actions := make(chan string, 20)
	expires := time.Now().Add(30 * time.Second)
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Action, State string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		actions <- req.Action + req.State
		switch req.Action {
		case "claim":
			json.NewEncoder(w).Encode(testJob("synthetic", expires))
		case "renew":
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "lease_expires_at": expires})
		case "complete":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			io.WriteString(w, `{"ok":true}`)
		}
	}))
	defer s.Close()
	w := worker{cfg: config{dir: t.TempDir(), fileConfig: fileConfig{Mode: "synthetic"}}, api: api{s.URL + apiPath, testStationToken, s.Client()}, log: slog.New(slog.NewJSONHandler(io.Discard, nil)), session: func() string { return "none" }}
	ctx := context.Background()
	if err := w.tick(ctx); err == nil || err.Error() != "http_503" {
		t.Fatalf("expected ambiguous complete error, got %v", err)
	}
	if err := w.tick(ctx); err != nil {
		t.Fatal(err)
	}
	var got []string
	for len(actions) > 0 {
		got = append(got, <-actions)
	}
	want := []string{"heartbeatready", "claim", "renew", "heartbeatbusy", "event", "event", "event", "event", "complete", "heartbeatbusy"}
	if !reflect.DeepEqual(got, want) || !w.holdUntil.Equal(expires) {
		t.Fatalf("lease was not held: %v; expiry %v", got, w.holdUntil)
	}
}

func TestClaimResponseValidation(t *testing.T) {
	for _, c := range []struct {
		name, response string
		valid          bool
	}{
		{"no_job", `{"job":null}`, true},
		{"missing_field", `{}`, false},
		{"unsupported", `{"job":{"kind":"synthetic"}}`, false},
		{"too_big", strings.Repeat(" ", maxResponse+1) + `{"job":null}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, c.response) }))
			defer s.Close()
			a := api{s.URL + apiPath, testStationToken, s.Client()}
			j, err := a.claim(context.Background())
			if j != nil || (err == nil) != c.valid {
				t.Fatalf("unexpected claim result: %v, %v", j, err)
			}
		})
	}
}

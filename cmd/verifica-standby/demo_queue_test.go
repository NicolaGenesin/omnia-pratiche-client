//go:build demo_fill

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDemoQueueTLS(t *testing.T) {
	token := "om2_" + strings.Repeat("q", 43)
	lease := "00000000-0000-4000-8000-000000000001"
	var calls []demoMessage
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", 401)
			return
		}
		var m demoMessage
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			http.Error(w, "invalid", 400)
			return
		}
		calls = append(calls, m)
		w.Header().Set("Content-Type", "application/json")
		switch m.Action {
		case "demo_listen_v2":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "state": "prepared", "field": "vin"})
		case "demo_claim_v2":
			_ = json.NewEncoder(w).Encode(map[string]any{"demo": map[string]any{"lease_token": lease, "expires_at": time.Now().Add(90 * time.Second), "job": demoJob{Request: 5, Case: "passaggio_proprieta", Source: vinSource, VIN: "ZZZ00000000000000"}}})
		case "demo_write":
			_ = json.NewEncoder(w).Encode(demoAck{true, time.Now().Add(60 * time.Second)})
		case "demo_finish":
			_ = json.NewEncoder(w).Encode(demoAck{OK: true})
		default:
			http.Error(w, "bad action", 400)
		}
	}))
	defer s.Close()
	q := demoQueue{s.URL, token, s.Client()}
	if state, field, err := q.listen(); err != nil || state != "prepared" || field != "vin" {
		t.Fatal("listener heartbeat not acknowledged")
	}
	l, j, e := q.claim()
	if e != nil || l == nil || j.Request != 5 || j.VIN != "ZZZ00000000000000" || j.Brand != "" {
		t.Fatal("lease validation failed", e)
	}
	if _, e = q.authorize(l.Token); e != nil {
		t.Fatal(e)
	}
	if e = q.finish(l.Token, "verified"); e != nil {
		t.Fatal(e)
	}
	expected := []demoMessage{{Action: "demo_listen_v2"}, {Action: "demo_claim_v2"}, {Action: "demo_write", Token: lease}, {Action: "demo_finish", Token: lease, Outcome: "verified"}}
	if !reflect.DeepEqual(calls, expected) {
		t.Fatal("unexpected request fields or order")
	}
}

func TestDemoQueueNoRedirectAndBoundedResponse(t *testing.T) {
	for _, caseName := range []string{"redirect", "oversize", "no_job"} {
		t.Run(caseName, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/" {
					t.Error("redirect reached")
					http.Error(w, "redirected", 418)
					return
				}
				if caseName == "redirect" {
					http.Redirect(w, r, "/leak", 307)
					return
				}
				if caseName == "oversize" {
					_, _ = w.Write([]byte(strings.Repeat("x", 5000)))
					return
				}
				_, _ = w.Write([]byte(`{"demo":null}`))
			}))
			defer s.Close()
			q := demoQueue{s.URL, "om2_" + strings.Repeat("z", 43), demoHTTP()}
			l, _, e := q.claim()
			if l != nil || ((e == nil) != (caseName == "no_job")) {
				t.Fatalf("unexpected lease/result %v %v", l != nil, e)
			}
		})
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"time"

	"omnia-step2-client/internal/praticademo"
)

const praticaField = "vin"
const praticaCase = "passaggio_proprieta"

var utcExpiry = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|\+00:00)$`)

type praticaCandidate struct {
	RunID     int64  `json:"run_id"`
	RequestID int64  `json:"request_id"`
	Field     string `json:"field"`
}

func (c praticaCandidate) valid() bool {
	// The dashboard uses JS integers; larger values would not round trip.
	const maxSafeID = 1<<53 - 1
	return c.RunID > 0 && c.RunID <= maxSafeID && c.RequestID > 0 && c.RequestID <= maxSafeID && c.Field == praticaField
}

type praticaLease struct {
	praticaCandidate
	Case    string `json:"case_type"`
	VIN     string `json:"vin"`
	Token   string `json:"lease_token"`
	Expires string `json:"expires_at"`
	cutoff  time.Time
}

// Match JSON keys exactly; encoding/json's struct decoder would otherwise
// accept duplicates and aliases such as "Mode" in place of "mode".
func objectKeys(raw []byte, requireAll bool, keys ...string) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		seen[key] = false
	}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		used, expected := seen[key]
		if err != nil || !ok || !expected || used || d.Decode(new(json.RawMessage)) != nil {
			return false
		}
		seen[key] = true
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return false
	}
	if requireAll {
		for _, used := range seen {
			if !used {
				return false
			}
		}
	}
	return true
}

func decodePratica(raw json.RawMessage, out any, keys ...string) bool {
	return objectKeys(raw, true, keys...) && json.Unmarshal(raw, out) == nil
}

func praticaCutoff(value string, started time.Time, cap, maxFuture time.Duration) (time.Time, bool) {
	expires, err := time.Parse(time.RFC3339Nano, value)
	if !utcExpiry.MatchString(value) || err != nil || expires.After(started.Add(maxFuture)) {
		return time.Time{}, false
	}
	cutoff := started.Add(cap) // monotonic clock, even if station time changes
	wall := expires.Add(-leaseMargin)
	if wall.Before(cutoff) {
		cutoff = started.Add(wall.Sub(started))
	}
	return cutoff, time.Now().Before(cutoff)
}

func (a api) praticaListen(ctx context.Context) (*praticaCandidate, error) {
	var raw json.RawMessage
	if err := a.do(ctx, struct {
		Action  string `json:"action"`
		Version string `json:"version"`
	}{"pratica_listen", version}, &raw); err != nil {
		return nil, err
	}
	var reply struct {
		OK  bool            `json:"ok"`
		Job json.RawMessage `json:"job"`
	}
	if !decodePratica(raw, &reply, "ok", "job") || !reply.OK {
		return nil, errResponse
	}
	if bytes.Equal(reply.Job, []byte("null")) {
		return nil, nil
	}
	var candidate praticaCandidate
	if !decodePratica(reply.Job, &candidate, "run_id", "request_id", "field") || !candidate.valid() {
		return nil, errResponse
	}
	return &candidate, nil
}

func (a api) praticaReport(ctx context.Context, c praticaCandidate, phase praticademo.Phase) (bool, error) {
	if !c.valid() || !phase.Valid() {
		return false, errResponse
	}
	var raw json.RawMessage
	if err := a.do(ctx, struct {
		Action string            `json:"action"`
		RunID  int64             `json:"run_id"`
		Phase  praticademo.Phase `json:"phase"`
	}{"pratica_report", c.RunID, phase}, &raw); err != nil {
		return false, err
	}
	var reply struct {
		OK     bool  `json:"ok"`
		Active *bool `json:"active"`
	}
	if !decodePratica(raw, &reply, "ok", "active") || !reply.OK || reply.Active == nil {
		return false, errResponse
	}
	return *reply.Active, nil
}

func (a api) praticaClaim(ctx context.Context, c praticaCandidate) (*praticaLease, error) {
	if !c.valid() {
		return nil, errResponse
	}
	var raw json.RawMessage
	started := time.Now()
	if err := a.do(ctx, struct {
		Action string `json:"action"`
		RunID  int64  `json:"run_id"`
	}{"pratica_claim", c.RunID}, &raw); err != nil {
		return nil, err
	}
	var reply struct {
		Job json.RawMessage `json:"job"`
	}
	if !decodePratica(raw, &reply, "job") {
		return nil, errResponse
	}
	if bytes.Equal(reply.Job, []byte("null")) {
		return nil, nil
	}
	var j praticaLease
	if !decodePratica(reply.Job, &j, "run_id", "request_id", "field", "case_type", "vin", "lease_token", "expires_at") ||
		!j.praticaCandidate.valid() || j.praticaCandidate != c || j.Case != praticaCase ||
		!praticademo.ValidVIN(j.VIN) || !uuidPattern.MatchString(j.Token) {
		return nil, errResponse
	}
	var valid bool
	if j.cutoff, valid = praticaCutoff(j.Expires, started, 85*time.Second, 100*time.Second); !valid {
		return nil, errResponse
	}
	return &j, nil
}

type praticaLeaseRequest struct {
	Action  string `json:"action"`
	RunID   int64  `json:"run_id"`
	Token   string `json:"lease_token"`
	Outcome string `json:"outcome,omitempty"`
}

func (a api) praticaBegin(ctx context.Context, j *praticaLease) (time.Time, error) {
	var raw json.RawMessage
	started := time.Now()
	if err := a.do(ctx, praticaLeaseRequest{Action: "pratica_begin", RunID: j.RunID, Token: j.Token}, &raw); err != nil {
		return time.Time{}, err
	}
	var reply struct {
		OK      bool   `json:"ok"`
		Expires string `json:"expires_at"`
	}
	if !decodePratica(raw, &reply, "ok", "expires_at") || !reply.OK {
		return time.Time{}, errResponse
	}
	cutoff, valid := praticaCutoff(reply.Expires, started, 55*time.Second, 65*time.Second)
	if !valid || ctx.Err() != nil {
		return time.Time{}, errResponse
	}
	return cutoff, nil
}

func (a api) praticaFinish(ctx context.Context, j *praticaLease, outcome string) error {
	switch outcome {
	case "verified", "no_change", "uncertain":
	default:
		return errResponse
	}
	var raw json.RawMessage
	if err := a.do(ctx, praticaLeaseRequest{"pratica_finish", j.RunID, j.Token, outcome}, &raw); err != nil {
		return err
	}
	var reply struct {
		OK bool `json:"ok"`
	}
	if !decodePratica(raw, &reply, "ok") || !reply.OK {
		return errResponse
	}
	return nil
}

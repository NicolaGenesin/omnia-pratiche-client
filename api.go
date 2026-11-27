package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"time"
)

const maxResponse = 128 * 1024
const requestTimeout = 4 * time.Second

var errStale = errors.New("stale_lease")
var errResponse = errors.New("invalid_response")
var uuidPattern = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)

type api struct {
	endpoint string
	token    string
	http     *http.Client
}

type heartbeatRequest struct {
	Action  string `json:"action"`
	State   string `json:"state"`
	Reason  string `json:"reason"`
	Version string `json:"version"`
}

type jobRequest struct {
	Action     string `json:"action"`
	ID         int64  `json:"id"`
	LeaseToken string `json:"lease_token"`
	Outcome    string `json:"outcome,omitempty"`
	Code       string `json:"code,omitempty"`
}

type ack struct {
	OK      bool      `json:"ok"`
	Expires time.Time `json:"lease_expires_at"`
}

type job struct {
	ID      int64           `json:"id"`
	Kind    string          `json:"kind"`
	Token   string          `json:"lease_token"`
	Expires time.Time       `json:"lease_expires_at"`
	Payload json.RawMessage `json:"payload"`
}

func httpClient() *http.Client {
	return &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: requestTimeout, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:    requestTimeout,
			IdleConnTimeout:        60 * time.Second,
			MaxResponseHeaderBytes: 16 * 1024,
			ForceAttemptHTTP2:      true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (a api) do(ctx context.Context, in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return errors.New("request_encoding")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(b))
	if err != nil {
		return errors.New("request_init")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)
	// Do not make a request replayable after a network failure or redirect.
	req.GetBody = nil
	res, err := a.http.Do(req)
	if err != nil {
		return errors.New("transport_error")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusConflict {
		return errStale
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("http_%d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, out) != nil {
		return errResponse
	}
	return nil
}

func (a api) heartbeat(ctx context.Context, state, reason string) error {
	var reply ack
	if err := a.do(ctx, heartbeatRequest{"heartbeat", state, reason, version}, &reply); err != nil {
		return err
	}
	if !reply.OK {
		return errResponse
	}
	return nil
}

func (a api) claim(ctx context.Context) (*job, error) {
	var reply struct {
		Job json.RawMessage `json:"job"`
	}
	if err := a.do(ctx, struct {
		Action string `json:"action"`
	}{"claim"}, &reply); err != nil {
		return nil, err
	}
	if string(reply.Job) == "null" {
		return nil, nil
	}
	var j job
	if json.Unmarshal(reply.Job, &j) != nil || j.ID <= 0 || !uuidPattern.MatchString(j.Token) || j.Expires.IsZero() {
		return nil, errResponse
	}
	var payload map[string]json.RawMessage
	var scenario string
	valid := json.Unmarshal(j.Payload, &payload) == nil && len(payload) == 1 && json.Unmarshal(payload["scenario"], &scenario) == nil && scenario == "connectivity"
	j.Payload = nil // no task data survives validation or enters commands or logs
	if j.Kind != "synthetic" || !valid {
		return &j, errResponse
	}
	return &j, nil
}

func (a api) update(ctx context.Context, j *job, action, outcome, code string) (ack, error) {
	var reply ack
	if err := a.do(ctx, jobRequest{action, j.ID, j.Token, outcome, code}, &reply); err != nil {
		return ack{}, err
	}
	if !reply.OK || (action == "renew" && reply.Expires.IsZero()) {
		return ack{}, errResponse
	}
	return reply, nil
}

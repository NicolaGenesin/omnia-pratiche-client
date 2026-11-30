//go:build demo_fill

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

const demoEndpoint = "https://omnia-pratiche.vercel.app/api/step2/client"

var demoTokenRE = regexp.MustCompile(`^om2_[A-Za-z0-9_-]{43}$`)
var leaseRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var (
	errDemoUnreachable = errors.New("demo_queue_unreachable")
	errDemoDenied      = errors.New("demo_queue_denied")
)

type demoQueue struct {
	endpoint, bearer string
	client           *http.Client
}
type demoEnvelope struct {
	Token   string          `json:"lease_token"`
	Expires time.Time       `json:"expires_at"`
	Raw     json.RawMessage `json:"job"`
}
type demoMessage struct {
	Action  string `json:"action"`
	Token   string `json:"lease_token,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}
type demoListenMessage struct {
	Action string    `json:"action"`
	Phase  demoPhase `json:"phase"`
}
type demoAck struct {
	OK      bool      `json:"ok"`
	Expires time.Time `json:"expires_at"`
}

func demoHTTP() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (q demoQueue) post(msg any, result any) error {
	if !demoTokenRE.MatchString(q.bearer) {
		return errors.New("station_token_invalid")
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, q.endpoint, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+q.bearer)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := q.client.Do(req)
	if err != nil {
		return errDemoUnreachable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errDemoDenied
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil {
		return errDemoUnreachable
	}
	if len(b) > 4096 || json.Unmarshal(b, result) != nil {
		return errors.New("demo_protocol_invalid")
	}
	return nil
}

func (q demoQueue) claim() (*demoEnvelope, demoJob, error) {
	var reply struct {
		Demo json.RawMessage `json:"demo"`
	}
	if err := q.post(demoMessage{Action: "demo_claim_v2"}, &reply); err != nil {
		return nil, demoJob{}, err
	}
	if string(reply.Demo) == "null" {
		return nil, demoJob{}, nil
	}
	var lease demoEnvelope
	if json.Unmarshal(reply.Demo, &lease) != nil || !leaseRE.MatchString(lease.Token) || !lease.Expires.After(time.Now().Add(15*time.Second)) || lease.Expires.After(time.Now().Add(100*time.Second)) {
		return nil, demoJob{}, errors.New("demo_lease_invalid")
	}
	job, err := readDemoJob(bytes.NewReader(lease.Raw))
	if err != nil {
		return nil, demoJob{}, err
	}
	lease.Raw = nil
	return &lease, job, nil
}

func (q demoQueue) listen(phase demoPhase) (string, string, error) {
	if !phase.valid() {
		return "", "", errors.New("demo_phase_invalid")
	}
	var reply struct {
		OK    bool   `json:"ok"`
		State string `json:"state"`
		Field string `json:"field"`
	}
	if err := q.post(demoListenMessage{Action: "demo_listen_v3", Phase: phase}, &reply); err != nil {
		return "", "", err
	}
	if !reply.OK {
		return "", "", errors.New("demo_listener_unacknowledged")
	}
	if reply.State != "none" && reply.Field != "vin" && reply.Field != "brand" {
		return "", "", errors.New("demo_field_invalid")
	}
	switch reply.State {
	case "none":
		return "none", "", nil
	case "prepared", "queued", "leased", "writing", "verified", "no_change", "uncertain", "expired":
		return reply.State, reply.Field, nil
	default:
		return "", "", errors.New("demo_state_invalid")
	}
}

func (q demoQueue) authorize(token string) (time.Time, error) {
	var ack demoAck
	started := time.Now()
	if err := q.post(demoMessage{Action: "demo_write", Token: token}, &ack); err != nil {
		return time.Time{}, err
	}
	if !ack.OK || !ack.Expires.After(time.Now().Add(20*time.Second)) || ack.Expires.After(time.Now().Add(70*time.Second)) {
		return time.Time{}, errors.New("demo_write_not_authorized")
	}
	// Use a conservative local monotonic cutoff as well as the server timestamp.
	expiry := started.Add(55 * time.Second)
	if ack.Expires.Before(expiry) {
		expiry = ack.Expires
	}
	return expiry, nil
}

func (q demoQueue) finish(token, outcome string) error {
	var ack demoAck
	if err := q.post(demoMessage{Action: "demo_finish", Token: token, Outcome: outcome}, &ack); err != nil {
		return err
	}
	if !ack.OK {
		return errors.New("demo_result_unacknowledged")
	}
	return nil
}

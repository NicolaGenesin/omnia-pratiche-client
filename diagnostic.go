package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

const (
	diagnosticInterval    = 5 * time.Second
	diagnosticLifetime    = 5 * time.Minute
	diagnosticStopTimeout = 2 * time.Second
	diagnosticBodyLimit   = 4096
	diagnosticPartLimit   = 16
	diagnosticRowsPerPart = 96
)

type diagnosticState string

const (
	diagnosticReading    diagnosticState = "reading"
	diagnosticReady      diagnosticState = "ready"
	diagnosticIncomplete diagnosticState = "incomplete"
	diagnosticPaused     diagnosticState = "paused"
)

type diagnosticEnd string

func (e diagnosticEnd) Error() string { return string(e) }

const (
	diagnosticStopped diagnosticEnd = "stopped"
	diagnosticExpired diagnosticEnd = "expired"
	diagnosticHalted  diagnosticEnd = "halted"
	diagnosticLocked  diagnosticEnd = "session_unavailable"
	diagnosticFailed  diagnosticEnd = "unconfirmed"
)

type diagnosticResult struct {
	end              diagnosticEnd
	purgeUnconfirmed bool
}

type diagnosticCapture func(context.Context) ([][5]int, string)

type diagnosticOptions struct {
	statusEvery, captureEvery, safetyEvery, lifetime time.Duration
	onOpened                                         func()
}

func defaultDiagnosticOptions() diagnosticOptions {
	return diagnosticOptions{diagnosticInterval, diagnosticInterval, 200 * time.Millisecond, diagnosticLifetime, nil}
}

func (a api) diagnosticOpen(ctx context.Context) (string, error) {
	var raw json.RawMessage
	if err := a.do(ctx, struct {
		Action  string `json:"action"`
		Version string `json:"version"`
	}{"diag_open", version}, &raw); err != nil {
		return "", err
	}
	var reply struct {
		OK bool   `json:"ok"`
		ID string `json:"session_id"`
	}
	if !decodePratica(raw, &reply, "ok", "session_id") || !reply.OK || !uuidPattern.MatchString(reply.ID) {
		return "", errResponse
	}
	return reply.ID, nil
}

func (a api) diagnosticAck(ctx context.Context, req any) error {
	var raw json.RawMessage
	if err := a.do(ctx, req, &raw); err != nil {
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

func (a api) diagnosticTick(ctx context.Context, id string, state diagnosticState) error {
	return a.diagnosticAck(ctx, struct {
		Action string          `json:"action"`
		ID     string          `json:"session_id"`
		State  diagnosticState `json:"state"`
	}{"diag_tick", id, state})
}

func (a api) diagnosticStop(ctx context.Context, id string) error {
	return a.diagnosticAck(ctx, struct {
		Action string `json:"action"`
		ID     string `json:"session_id"`
	}{"diag_stop", id})
}

type diagnosticChunk struct {
	Action string   `json:"action"`
	ID     string   `json:"session_id"`
	Seq    int      `json:"seq"`
	Part   int      `json:"part"`
	Total  int      `json:"total"`
	Rows   [][5]int `json:"rows"`
}

// Match the station's numeric ranges and per-window graph before allowing
// any rows on the wire, even if a future capture routine changes its output.
func validDiagnosticRows(rows [][5]int) bool {
	if len(rows) == 0 || len(rows) > diagnosticPartLimit*diagnosticRowsPerPart {
		return false
	}
	window, nodes := 0, 0
	for _, row := range rows {
		w, parent, role, label, bits := row[0], row[1], row[2], row[3], row[4]
		if parent == -2 {
			if w != window+1 || w > 6 || role < 0 || role > 15 || label != 0 || bits != 0 {
				return false
			}
			window, nodes = w, 0
			continue
		}
		if window == 0 || w != window || role < 0 || role > 31 || label < 0 || label > 15 || bits < 0 || bits > 127 {
			return false
		}
		if (nodes == 0 && parent != -1) || (nodes != 0 && (parent < 0 || parent >= nodes)) {
			return false
		}
		nodes++
	}
	return true
}

// Preflight every part before sending any of them. With validated small
// integers, the 96-row cap is tighter than the encoded body limit.
func diagnosticParts(id string, seq int, rows [][5]int) ([]json.RawMessage, error) {
	if !uuidPattern.MatchString(id) || seq <= 0 || int64(seq) > 1<<53-1 || !validDiagnosticRows(rows) {
		return nil, errResponse
	}
	total := (len(rows) + diagnosticRowsPerPart - 1) / diagnosticRowsPerPart
	parts := make([]json.RawMessage, 0, total)
	for i := 0; i < total; i++ {
		first := i * diagnosticRowsPerPart
		req := diagnosticChunk{"diag_chunk", id, seq, i, total, rows[first:min(first+diagnosticRowsPerPart, len(rows))]}
		b, err := json.Marshal(req)
		if err != nil || len(b) > diagnosticBodyLimit {
			return nil, errResponse
		}
		parts = append(parts, b)
	}
	return parts, nil
}

type diagnosticTree struct {
	rows [][5]int
	hash [sha256.Size]byte
}

// A single-slot mailbox, not a queue. Only the uploader advances seq. It
// retains no previous tree: acknowledgement/deduplication uses only a hash.
type diagnosticMailbox struct {
	mu        sync.Mutex
	wake      chan struct{}
	state     diagnosticState
	latest    *diagnosticTree
	ackedHash [sha256.Size]byte
	acked     bool
	capturing bool
}

func (m *diagnosticMailbox) startCapture() {
	m.mu.Lock()
	m.capturing = true
	m.mu.Unlock()
}

func (m *diagnosticMailbox) publish(rows [][5]int, state string) {
	var tree *diagnosticTree
	observed := diagnosticIncomplete
	switch diagnosticState(state) {
	case diagnosticPaused:
		observed = diagnosticPaused
	case diagnosticReady, diagnosticIncomplete:
		if validDiagnosticRows(rows) {
			copyRows := append([][5]int(nil), rows...)
			if encoded, err := json.Marshal(copyRows); err == nil {
				tree = &diagnosticTree{copyRows, sha256.Sum256(encoded)}
				observed = diagnosticState(state)
			}
		}
	}
	m.mu.Lock()
	m.state, m.latest, m.capturing = observed, tree, false
	m.mu.Unlock()
	if tree != nil {
		select {
		case m.wake <- struct{}{}:
		default:
		}
	}
}

func (m *diagnosticMailbox) status() diagnosticState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.capturing || m.state == diagnosticReady && (!m.acked || m.latest.hash != m.ackedHash) {
		return diagnosticReading
	}
	return m.state
}

func (m *diagnosticMailbox) pending() *diagnosticTree {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.latest == nil || m.acked && m.latest.hash == m.ackedHash {
		return nil
	}
	return m.latest
}

func (m *diagnosticMailbox) current(tree *diagnosticTree) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.latest != nil && m.latest.hash == tree.hash
}

func (m *diagnosticMailbox) acknowledged(tree *diagnosticTree) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ackedHash, m.acked = tree.hash, true
}

// runDiagnostic operates only after opt-in and station lock acquisition. The
// capture, serialized uploads and periodic status have independent lifetimes
// within one cancellation domain. There is no automatic session or part retry.
func runDiagnostic(parent context.Context, a api, capture diagnosticCapture, safe func() diagnosticEnd, opt diagnosticOptions) (result diagnosticResult) {
	lifetime := min(opt.lifetime, diagnosticLifetime)
	// Retain the monotonic deadline and also refuse to send after the wall
	// cutoff, e.g. if the machine slept with a suspended monotonic clock.
	wallCutoff := time.Now().Add(lifetime).Round(0)
	deadline, release := context.WithTimeoutCause(parent, lifetime, diagnosticExpired)
	defer release()
	ctx, cancel := context.WithCancelCause(deadline)
	defer cancel(nil)
	permit := func() bool {
		if ctx.Err() != nil {
			return false
		}
		if !time.Now().Before(wallCutoff) {
			cancel(diagnosticExpired)
			return false
		}
		if end := safe(); end != "" {
			cancel(end)
			return false
		}
		return ctx.Err() == nil
	}
	var workers sync.WaitGroup
	var uploadDone <-chan struct{}
	var id string
	openAttempted := false
	defer func() {
		var end diagnosticEnd
		if !errors.As(context.Cause(ctx), &end) {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				end = diagnosticExpired
			} else {
				end = diagnosticStopped
			}
		}
		cancel(nil)
		defer workers.Wait() // retain the instance lock through local cleanup
		if uploadDone != nil {
			<-uploadDone // purge after uploads cease, not after helper cleanup
		}
		result.end = end
		if id != "" {
			stopCtx, stop := context.WithTimeout(context.Background(), diagnosticStopTimeout)
			defer stop()
			result.purgeUnconfirmed = a.diagnosticStop(stopCtx, id) != nil
		} else {
			// With a lost open acknowledgement we cannot identify the session
			// to stop. No local observation or upload has started in this case.
			result.purgeUnconfirmed = openAttempted
		}
	}()
	if !permit() {
		return result
	}
	workers.Go(func() {
		safety := time.NewTicker(opt.safetyEvery)
		defer safety.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-safety.C:
				if !permit() {
					return
				}
			}
		}
	})
	var err error
	openAttempted = true
	id, err = a.diagnosticOpen(ctx)
	if err != nil {
		cancel(diagnosticFailed)
		return result
	}
	if !permit() {
		return result
	}
	status := time.NewTicker(opt.statusEvery)
	defer status.Stop()
	if a.diagnosticTick(ctx, id, diagnosticReading) != nil {
		cancel(diagnosticFailed)
		return result
	}
	if opt.onOpened != nil && permit() {
		opt.onOpened()
	}
	mailbox := diagnosticMailbox{wake: make(chan struct{}, 1), state: diagnosticReading}
	workers.Go(func() {
		for permit() {
			mailbox.startCapture()
			rows, state := capture(ctx)
			if !permit() {
				return
			}
			mailbox.publish(rows, state)
			next := time.NewTimer(opt.captureEvery)
			select {
			case <-ctx.Done():
				next.Stop()
				return
			case <-next.C:
			}
		}
	})
	uploadFinished := make(chan struct{})
	uploadDone = uploadFinished
	workers.Go(func() {
		defer close(uploadFinished)
		seq := 1
		for {
			select {
			case <-ctx.Done():
				return
			case <-mailbox.wake:
			}
			for permit() {
				tree := mailbox.pending()
				if tree == nil {
					break
				}
				parts, err := diagnosticParts(id, seq, tree.rows)
				if err != nil {
					cancel(diagnosticFailed)
					return
				}
				if !mailbox.current(tree) {
					continue // discard superseded data before the first part
				}
				for _, part := range parts {
					if !permit() {
						return
					}
					if a.diagnosticAck(ctx, part) != nil {
						cancel(diagnosticFailed)
						return
					}
				}
				mailbox.acknowledged(tree)
				seq++
			}
		}
	})
	for {
		select {
		case <-ctx.Done():
			return result
		case <-status.C:
			if !permit() {
				return result
			}
			if a.diagnosticTick(ctx, id, mailbox.status()) != nil {
				cancel(diagnosticFailed)
				return result
			}
		}
	}
}

package main

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

const leaseMargin = 2 * time.Second
const maxPollDelay = time.Minute

var errLeaseBudget = errors.New("insufficient_lease_budget")

type worker struct {
	cfg                   config
	api                   api
	log                   *slog.Logger
	session               func() string
	probe                 func(context.Context, string) bool
	holdUntil             time.Time
	lastState, lastReason string
}

func (w *worker) availability(ctx context.Context) (string, string) {
	if halted(w.cfg.dir) {
		return "unavailable", "configuration"
	}
	if reason := w.session(); reason != "none" {
		return "unavailable", reason
	}
	if w.cfg.AgentDesktop != "" && !w.probe(ctx, w.cfg.AgentDesktop) {
		return "unavailable", "agent_unavailable"
	}
	if w.cfg.Mode != "synthetic" {
		return "unavailable", "pratica_unavailable"
	}
	if halted(w.cfg.dir) {
		return "unavailable", "configuration"
	}
	if reason := w.session(); reason != "none" {
		return "unavailable", reason
	}
	return "ready", "none"
}

func (w *worker) tick(ctx context.Context) error {
	state, reason := w.availability(ctx)
	if state == "ready" && time.Now().Before(w.holdUntil) {
		state = "busy"
	}
	if state != w.lastState || reason != w.lastReason {
		w.log.Debug("heartbeat", "state", state, "reason", reason)
		w.lastState, w.lastReason = state, reason
	}
	if err := w.api.heartbeat(ctx, state, reason); err != nil {
		return err
	}
	if state != "ready" || halted(w.cfg.dir) || w.session() != "none" {
		return nil
	}
	j, err := w.api.claim(ctx)
	if j != nil {
		w.holdUntil = j.Expires
		w.log.Debug("claim", "job_id", j.ID)
	}
	if err != nil || j == nil {
		return err
	}
	return w.runJob(ctx, j)
}

func (w *worker) runJob(ctx context.Context, j *job) (retErr error) {
	log := w.log.With("job_id", j.ID)
	defer func() {
		if retErr != nil {
			log.Warn("job_paused", "code", retErr.Error())
		}
		if errors.Is(retErr, errStale) {
			w.holdUntil = time.Time{}
		}
	}()
	permit := func() error {
		if halted(w.cfg.dir) {
			return errors.New("halted")
		}
		if reason := w.session(); reason != "none" {
			return errors.New(reason)
		}
		if !time.Now().Before(j.Expires.Add(-leaseMargin)) {
			return errLeaseBudget
		}
		return nil
	}
	// No local side effects are permitted, even in the synthetic path. Each
	// station request is lease-scoped and bounded by both HTTP and lease clocks.
	withinLease := func(fn func(context.Context) error) error {
		if err := permit(); err != nil {
			return err
		}
		req, cancel := context.WithDeadline(ctx, j.Expires.Add(-leaseMargin))
		defer cancel()
		if req.Err() != nil {
			return errLeaseBudget
		}
		return fn(req)
	}
	if err := withinLease(func(req context.Context) error {
		reply, err := w.api.update(req, j, "renew", "", "")
		if err != nil {
			return err
		}
		j.Expires = reply.Expires
		w.holdUntil = j.Expires
		log.Debug("lease_renewed")
		return nil
	}); err != nil {
		return err
	}
	if err := withinLease(func(req context.Context) error { return w.api.heartbeat(req, "busy", "none") }); err != nil {
		return err
	}
	for _, code := range []string{"started", "preflight_ok", "simulated", "finished"} {
		if err := withinLease(func(req context.Context) error {
			_, err := w.api.update(req, j, "event", "", code)
			return err
		}); err != nil {
			return err
		}
		log.Debug("job_event", "code", code)
	}
	if err := withinLease(func(req context.Context) error {
		_, err := w.api.update(req, j, "complete", "simulated", "simulated")
		return err
	}); err != nil {
		return err
	}
	w.holdUntil = time.Time{}
	log.Info("job_completed", "outcome", "simulated")
	return nil
}

func (w *worker) run(ctx context.Context) {
	w.runPollLoop(ctx, w.tick)
}

func retryDelay(base time.Duration, failures int) time.Duration {
	for i := 0; i < failures && base < maxPollDelay; i++ {
		base *= 2
	}
	return min(base, maxPollDelay)
}

func (w *worker) runPollLoop(ctx context.Context, tick func(context.Context) error) {
	p := livePoll{dir: w.cfg.dir, base: w.cfg.poll, interval: w.cfg.poll}
	p.refresh(w.log)
	w.log.Info("poll_interval_active", "poll_ms", p.interval.Milliseconds())
	failures := 0
	for ctx.Err() == nil {
		err := tick(ctx)
		finished := time.Now()
		if ctx.Err() != nil {
			return
		}
		p.refresh(w.log)
		var floor time.Duration
		if err != nil {
			failures = min(failures+1, 8)
			floor = retryDelay(p.interval, failures)
			w.log.Warn("cycle_failed", "code", err.Error(), "retry_ms", floor.Milliseconds())
		} else {
			failures = 0
		}
		if !w.waitForPoll(ctx, &p, finished, failures, floor) {
			return
		}
	}
}

// Preserve backoff already scheduled on a failed cycle, even if the slider is
// shortened. Reschedule a healthy cycle relative to the last completion.
func (w *worker) waitForPoll(ctx context.Context, p *livePoll, finished time.Time, failures int, floor time.Duration) bool {
	due := func() time.Time { return finished.Add(max(floor, retryDelay(p.interval, failures))) }
	timer := time.NewTimer(time.Until(due()))
	defer timer.Stop()
	reload := time.NewTicker(pollReload)
	defer reload.Stop()
	for {
		previous := p.interval
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			p.refresh(w.log)
			if remaining := time.Until(due()); remaining > 0 {
				timer.Reset(remaining)
				continue
			}
			return ctx.Err() == nil
		case <-reload.C:
			p.refresh(w.log)
			if p.interval != previous {
				timer.Reset(time.Until(due()))
			}
		}
	}
}

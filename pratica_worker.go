package main

import (
	"context"
	"log/slog"
	"time"

	"omnia-step2-client/internal/praticademo"
)

const (
	praticaPreflight = 75 * time.Second
	praticaProbeTime = 30 * time.Second
	praticaWriteTime = 5 * time.Second
)

type praticaAttempt struct {
	praticaCandidate
	until    time.Time
	phase    praticademo.Phase
	reported praticademo.Phase
	stopped  bool
}

type praticaListener struct {
	api    api
	log    *slog.Logger
	guard  func() bool
	openUI func() (praticademo.UI, error)
	ui     praticademo.UI
	seen   map[int64]*praticaAttempt
	idle   bool
}

func (w *worker) runPratica(ctx context.Context) {
	p := praticaListener{
		api: w.api, log: w.log,
		guard:  func() bool { return !halted(w.cfg.dir) && w.session() == "none" },
		openUI: praticademo.OpenUI,
		seen:   make(map[int64]*praticaAttempt),
	}
	defer func() {
		if p.ui != nil {
			p.ui.Close()
		}
	}()
	p.log.Info("pratica_phase", "phase", praticademo.Starting)
	w.runPollLoop(ctx, p.tick)
}

func (p *praticaListener) allowed(ctx context.Context) bool {
	return ctx.Err() == nil && p.guard() && ctx.Err() == nil
}

func (p *praticaListener) setPhase(a *praticaAttempt, log *slog.Logger, phase praticademo.Phase) {
	if a.phase != phase {
		a.phase = phase
		log.Info("pratica_phase", "phase", phase)
	}
}

// A false active acknowledgment closes the run: don't probe or send any more
// requests for it. A dropped report stops this phase until a new listen reply.
func (p *praticaListener) report(ctx context.Context, a *praticaAttempt, log *slog.Logger, phase praticademo.Phase) (bool, error) {
	p.setPhase(a, log, phase)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	active, err := p.api.praticaReport(ctx, a.praticaCandidate, phase)
	if err != nil {
		log.Warn("pratica_report_unconfirmed", "code", err.Error())
		return false, err
	}
	a.reported = phase
	if !active {
		a.stopped = true
		log.Info("pratica_outcome", "outcome", "no_change", "code", "run_inactive")
	}
	return active, nil
}

func (p *praticaListener) tick(ctx context.Context) error {
	candidate, err := p.api.praticaListen(ctx)
	if err != nil {
		return err
	}
	if candidate == nil {
		if !p.idle {
			p.log.Info("pratica_phase", "phase", praticademo.WaitingDashboard)
			p.idle = true
		}
		return nil
	}
	p.idle = false
	a := p.seen[candidate.RunID]
	if a == nil {
		a = &praticaAttempt{praticaCandidate: *candidate, until: time.Now().Add(praticaPreflight)}
		p.seen[a.RunID] = a
		p.log.Info("pratica_considered", "request_id", a.RequestID, "run_id", a.RunID)
	}
	log := p.log.With("request_id", a.RequestID, "run_id", a.RunID)
	if a.stopped {
		return nil
	}
	if a.praticaCandidate != *candidate {
		a.stopped = true
		log.Warn("pratica_outcome", "outcome", "no_change", "code", "candidate_changed")
		return errResponse
	}
	if !time.Now().Before(a.until) {
		return p.preflightTimeout(ctx, a, log)
	}
	// Always establish dashboard readiness before attempting local discovery.
	pre, cancel := context.WithDeadline(ctx, a.until)
	defer cancel()
	if a.reported == "" {
		if active, err := p.report(pre, a, log, praticademo.CheckingWindow); !active || err != nil {
			return err
		}
	}
	probe, endProbe := context.WithTimeout(pre, praticaProbeTime)
	draft, phase := p.selectDraft(probe)
	endProbe()
	if !time.Now().Before(a.until) {
		return p.preflightTimeout(ctx, a, log)
	}
	if phase == "" && !p.allowed(pre) {
		phase = praticademo.LocalUnavailable
	}
	if phase != "" {
		if phase != a.reported {
			_, err := p.report(pre, a, log, phase)
			return err
		}
		return nil
	}
	if active, err := p.report(pre, a, log, praticademo.ReadyToClaim); !active || err != nil {
		return err
	}
	if !p.allowed(pre) {
		if !time.Now().Before(a.until) {
			return p.preflightTimeout(ctx, a, log)
		}
		_, err := p.report(pre, a, log, praticademo.LocalUnavailable)
		return err
	}
	// Consume our one attempt before sending claim: its reply can be lost.
	a.stopped = true
	log.Info("pratica_claim_requested")
	j, err := p.api.praticaClaim(pre, a.praticaCandidate)
	if err != nil {
		log.Warn("pratica_outcome", "outcome", "no_change", "code", "claim_unconfirmed")
		return err
	}
	if j == nil {
		log.Info("pratica_outcome", "outcome", "no_change", "code", "claim_empty")
		return nil
	}
	log.Info("pratica_claimed")
	outcome := p.fill(ctx, log, j, draft)
	// Reporting is necessary even after Ctrl+C or a lost Begin reply. It
	// cannot cause UI changes and is attempted only once, with its own limit.
	finish, endFinish := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
	defer endFinish()
	err = p.api.praticaFinish(finish, j, outcome)
	log.Info("pratica_outcome", "outcome", outcome, "dashboard_confirmed", err == nil)
	return err
}

func (p *praticaListener) preflightTimeout(ctx context.Context, a *praticaAttempt, log *slog.Logger) error {
	a.stopped = true
	if active, err := p.report(ctx, a, log, praticademo.PreflightTimeout); active || err != nil {
		log.Info("pratica_outcome", "outcome", "no_change", "code", "preflight_timeout")
		return err
	}
	return nil
}

func (p *praticaListener) selectDraft(ctx context.Context) (praticademo.Draft, praticademo.Phase) {
	if !p.allowed(ctx) {
		return nil, praticademo.LocalUnavailable
	}
	if p.ui == nil {
		ui, err := p.openUI()
		if err != nil {
			return nil, praticademo.HelperUnavailable
		}
		p.ui = ui
	}
	draft, phase := p.ui.Select(ctx)
	if phase != "" {
		return nil, phase
	}
	if phase = draft.CheckEmptyVIN(ctx); phase != "" {
		return nil, phase
	}
	return draft, ""
}

func (p *praticaListener) checkDraft(ctx context.Context, log *slog.Logger, draft praticademo.Draft) bool {
	if !p.allowed(ctx) {
		log.Warn("pratica_phase", "phase", praticademo.LocalUnavailable)
		return false
	}
	if phase := draft.CheckEmptyVIN(ctx); phase != "" {
		log.Warn("pratica_phase", "phase", phase)
		return false
	}
	if !p.allowed(ctx) {
		log.Warn("pratica_phase", "phase", praticademo.LocalUnavailable)
		return false
	}
	return true
}

func (p *praticaListener) fill(ctx context.Context, log *slog.Logger, job *praticaLease, draft praticademo.Draft) string {
	claimed, endClaim := context.WithDeadline(ctx, job.cutoff)
	defer endClaim()
	log.Info("pratica_final_preflight")
	if !p.checkDraft(claimed, log, draft) {
		return "no_change"
	}
	log.Info("pratica_begin_requested")
	if !p.allowed(claimed) {
		return "no_change"
	}
	if time.Until(job.cutoff) <= requestTimeout {
		log.Warn("pratica_begin_not_sent", "code", "insufficient_lease_budget")
		return "no_change"
	}
	cutoff, err := p.api.praticaBegin(claimed, job)
	if err != nil {
		log.Warn("pratica_begin_unconfirmed", "code", err.Error())
		return "no_change"
	}
	endClaim()
	log.Info("pratica_begin_accepted")
	// Recheck after the network round trip as well: the only target, expected
	// case, checked Standby and exact, live-empty field are all still required.
	permitted, endPermit := context.WithDeadline(ctx, cutoff)
	defer endPermit()
	if !p.checkDraft(permitted, log, draft) {
		return "no_change"
	}
	// Honor a stop received while the final local checks ran, including after
	// Begin. Missing or negative acknowledgment never starts the helper.
	if time.Until(cutoff) <= requestTimeout+praticaWriteTime {
		log.Warn("pratica_write_not_invoked", "code", "insufficient_permit_budget")
		return "no_change"
	}
	active, err := p.api.praticaReport(permitted, job.praticaCandidate, praticademo.ReadyToWrite)
	if err != nil || !active {
		log.Warn("pratica_write_not_invoked", "code", "last_stop_check_not_confirmed")
		return "no_change"
	}
	write, endWrite := context.WithTimeout(permitted, praticaWriteTime)
	defer endWrite()
	log.Info("pratica_write_requested")
	if !draft.TrySetVIN(write, job.VIN, func() bool {
		return p.allowed(write) && time.Until(cutoff) > praticaWriteTime
	}) {
		log.Warn("pratica_write_not_invoked")
		return "no_change"
	}
	endWrite()
	// Readback is safe and necessary after invocation even if the helper
	// errors or the local session/HALT changes. Never try to set again.
	log.Info("pratica_readback_started")
	check, endCheck := context.WithTimeout(context.WithoutCancel(ctx), praticaProbeTime)
	defer endCheck()
	if draft.VerifyVIN(check, job.VIN) {
		return "verified"
	}
	return "uncertain"
}

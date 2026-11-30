//go:build demo_fill

package main

import "time"

type demoPhase string

const (
	phaseStarting          demoPhase = "starting"
	phaseWaitingDashboard  demoPhase = "waiting_dashboard"
	phaseCheckingWindow    demoPhase = "checking_window"
	phaseInventoryFailed   demoPhase = "inventory_failed"
	phaseWindowNotFound    demoPhase = "window_not_found"
	phaseWindowAmbiguous   demoPhase = "window_ambiguous"
	phaseWindowUnavailable demoPhase = "window_unavailable"
	phaseSnapshotFailed    demoPhase = "snapshot_failed"
	phaseWrongForm         demoPhase = "wrong_form"
	phaseStandbyUnverified demoPhase = "standby_unverified"
	phaseFieldUnavailable  demoPhase = "field_unavailable"
	phaseFieldUnreadable   demoPhase = "field_unreadable"
	phaseFieldNotEmpty     demoPhase = "field_not_empty"
	phaseReadyToClaim      demoPhase = "ready_to_claim"
	phasePreflightTimeout  demoPhase = "preflight_timeout"
)

func (p demoPhase) valid() bool {
	switch p {
	case phaseStarting, phaseWaitingDashboard, phaseCheckingWindow, phaseInventoryFailed,
		phaseWindowNotFound, phaseWindowAmbiguous, phaseWindowUnavailable, phaseSnapshotFailed,
		phaseWrongForm, phaseStandbyUnverified, phaseFieldUnavailable, phaseFieldUnreadable,
		phaseFieldNotEmpty, phaseReadyToClaim, phasePreflightTimeout:
		return true
	default:
		return false
	}
}

func demoTargetPhase(reason string) demoPhase {
	switch reason {
	case "":
		return ""
	case praticaMissing:
		return phaseWindowNotFound
	case praticaAmbiguous:
		return phaseWindowAmbiguous
	default:
		return phaseWindowUnavailable
	}
}

type demoListenFunc func(demoPhase) (state, field string, err error)
type demoProbeFunc func(field string) (claim func() string, failure demoPhase)

// Only a confirmed queued response allows a read-only probe. The successful
// probe is followed by a ready heartbeat for the same field before the sole
// claim; no heartbeat, report failure, or stale candidate can trigger a write.
func listenDemo(log *demoLog, listen demoListenFunc, probe demoProbeFunc, now func() time.Time, wait func(time.Duration)) string {
	deadline := now().Add(15 * time.Minute)
	var activeUntil time.Time
	var queueField string
	var claim func() string
	var phase demoPhase
	setPhase := func(next demoPhase) {
		if phase != next {
			phase = next
			log.note(demoEvent(phase))
		}
	}
	setPhase(phaseStarting)
	failures := 0
	for {
		if log.failed {
			return "Nessuna modifica: impossibile registrare il log locale."
		}
		tick := now()
		if !activeUntil.IsZero() && (!tick.Before(activeUntil) || !tick.Before(deadline)) {
			last := demoLogMessages[demoEvent(phase)]
			setPhase(phasePreflightTimeout)
			if _, _, err := listen(phase); err != nil {
				log.networkError(err)
			}
			return "Job non ritirato: tempo scaduto. " + last + " Nessuna modifica. Prima di riprovare, usa Resetta prova reale in dashboard."
		}
		if !tick.Before(deadline) {
			break
		}

		state, field, err := listen(phase)
		if err != nil {
			// Don't claim on a preflight that predates a lost or invalid reply.
			if claim != nil {
				claim = nil
				setPhase(phaseCheckingWindow)
			}
			log.networkError(err)
			failures++
			if failures >= 4 {
				log.note("listen_failed")
				return "Nessuna modifica: ascolto della coda non confermato. Controlla rete, release e token di pc-demo."
			}
			wait(2 * time.Second)
			continue
		}
		if failures != 0 {
			log.note("listen_recovered")
			failures = 0
		}
		switch state {
		case "prepared": // Explicit action still required in the dashboard.
			activeUntil, queueField, claim = time.Time{}, "", nil
			setPhase(phaseWaitingDashboard)
		case "queued":
			if field != "brand" && field != "vin" {
				log.note("dashboard_invalid_reply")
				return "Nessuna modifica: campo della prova non riconosciuto."
			}
			if activeUntil.IsZero() {
				activeUntil = now().Add(75 * time.Second)
				log.note("dashboard_queued")
			}
			if tick = now(); !tick.Before(activeUntil) || !tick.Before(deadline) {
				continue
			}
			if field != queueField {
				queueField, claim = field, nil
				setPhase(phaseCheckingWindow)
				continue // let the dashboard show this before probing
			}
			if claim != nil && phase == phaseReadyToClaim && !log.failed {
				return claim()
			}
			ready, failure := probe(field)
			if ready != nil && failure == "" {
				claim = ready
				setPhase(phaseReadyToClaim)
				continue // require a new queued acknowledgement before claiming
			}
			if !failure.valid() {
				failure = phaseSnapshotFailed
			}
			setPhase(failure)
		case "leased", "writing":
			log.note(demoEvent("dashboard_" + state))
			return "Nessuna nuova modifica: la prova è già in lavorazione."
		case "none", "no_change", "verified", "expired", "uncertain":
			log.note(demoEvent("dashboard_" + state))
			return "Nessuna nuova modifica: la demo non è più disponibile. Controlla lo stato nella dashboard."
		}
		wait(2 * time.Second)
	}
	log.note("listen_timeout")
	return "Ascolto terminato senza ritirare un job. Riapri il programma per metterlo in ascolto."
}

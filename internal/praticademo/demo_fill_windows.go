//go:build windows && amd64

package praticademo

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type demoDesk struct {
	path, home string
	target     window

	field  string
	queue  demoQueue
	lease  *demoEnvelope
	permit time.Time
	log    *demoLog
	ready  func() bool
}

func (d demoDesk) sameTarget() error {
	return currentTarget(d.path, d.home, d.target)
}

func (d demoDesk) Snapshot() (snap, error) {
	var out snap
	if err := d.sameTarget(); err != nil {
		return out, err
	}
	if err := observe(d.path, d.home, &out, "snapshot", "--window-id", d.target.ID, "--timeout-ms", "10000"); err != nil {
		return out, err
	}
	return out, d.sameTarget()
}

func (d demoDesk) Read(ref string) (string, error) {

	var out struct {
		Ref      string  `json:"ref"`
		Property string  `json:"property"`
		Value    *string `json:"value"`
	}
	if err := observe(d.path, d.home, &out, "get", ref, "--property", "value"); err != nil {
		return "", err
	}
	if out.Ref != ref || out.Property != "value" || out.Value == nil || d.sameTarget() != nil {
		return "", errors.New("value unproven")
	}
	return *out.Value, nil
}

func (d *demoDesk) AllowWrite() error {
	if !d.ready() {
		d.log.note("local_guard_blocked")
		return errors.New("local guard blocked")
	}
	if err := d.sameTarget(); err != nil {
		d.log.note("intent_check_failed")
		return err
	}
	if d.lease == nil || !time.Now().Add(12*time.Second).Before(d.lease.Expires) {
		d.log.note("intent_check_failed")
		return errors.New("lease expired")
	}
	if d.log.failed {
		return errors.New("demo log unavailable")
	}
	if err := d.log.record("intent_requested"); err != nil {
		return err
	}
	var err error
	d.permit, err = d.queue.authorize(d.lease.Token)
	if err != nil {
		d.log.networkError(err)
		d.log.note("intent_unconfirmed")
	} else {
		err = d.log.record("intent_accepted")
	}
	return err
}

func (d demoDesk) Write(_, value string) bool {
	d.log.note("write_recheck")
	field, reason := emptyDemoField(d, d.target, d.field)
	if reason != "" {
		d.log.note(demoEvent(reason))
		return false
	}
	if !time.Now().Add(20 * time.Second).Before(d.permit) {
		d.log.note("write_permit_expired")
		return false
	}
	if !d.ready() {
		d.log.note("local_guard_blocked")
		return false
	}
	if d.log.failed || d.log.record("write_started") != nil {
		return false
	}
	var out any
	if observeInput(d.path, d.home, strings.NewReader(value), &out, "set-value", field.ref, "--stdin", "--timeout-ms", "3000") != nil {
		d.log.note("write_unconfirmed")
	} else {
		d.log.note("write_returned")
	}
	return true
}

func runDemo(acquire func(string) (func(), error), ready func(string) bool) (result string) {
	appData, err := os.UserConfigDir()
	if err != nil {
		return "Nessuna modifica: cartella APPDATA della postazione non disponibile; impossibile avviare il log locale."
	}
	dir := filepath.Join(appData, "OmniaStep2")
	log, err := startDemoLog(dir)
	if err != nil {
		return "Nessuna modifica: impossibile avviare il log locale. Controlla che la cartella %APPDATA%\\OmniaStep2 sia scrivibile."
	}
	defer func() {
		log.note("run_ended")
		if log.failed {
			result += "\nIl log locale potrebbe essere incompleto."
		}
		if result != "" {
			result += "\n\nLog locale: incolla in Esplora file\n" + demoLogExplorer
		}
	}()
	unlock, err := acquire(dir)
	if err != nil {
		log.note("instance_unavailable")
		return "Nessuna modifica: impossibile avviare la prova. Chiudi le altre istanze di omnia-step2.exe e riprova."
	}
	defer unlock()
	allowed := func() bool { return ready(dir) }
	home, err := os.MkdirTemp("", "omnia-demo-fill-")
	if err != nil {
		log.note("temp_unavailable")
		return "Nessuna modifica: cartella temporanea non disponibile."
	}
	defer os.RemoveAll(home)
	path, err := helper(home)
	if err != nil {
		log.note("helper_invalid")
		return "Nessuna modifica: componente UI Automation integrato non disponibile. Usa lo ZIP ufficiale di omnia-step2.exe."
	}
	log.note("helper_ready")
	f, err := os.Open(filepath.Join(dir, "station.token"))
	if err != nil {
		log.note("station_token_missing")
		return "Nessuna modifica: il token di pc-demo in %APPDATA%\\OmniaStep2\\station.token manca o non è accessibile. Non inviare il token in chat."
	}
	b, err := io.ReadAll(io.LimitReader(f, 257))
	_ = f.Close()
	token := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	if err != nil || len(b) > 256 || !demoTokenRE.MatchString(token) {
		log.note("station_token_invalid")
		return "Nessuna modifica: token di postazione non valido."
	}
	log.note("station_token_ready")
	if !allowed() {
		log.note("local_guard_blocked")
		return "Nessuna modifica: usa una sessione Windows interattiva sbloccata e controlla che non sia attivo HALT."
	}
	log.note("consent_waiting")
	if message("Ascolto della coda Omnia · Richiesta #5\n\nSolo nell'ambiente DEMO di Buffetti, su Passaggio di proprietà aperto in Standby. Verrà tentato solo il campo indicato in dashboard, se è vuoto. Nessun salvataggio o invio.\n\nDopo Sì, usa Avvia prova reale nella dashboard (Richiesta #5 → Pratica). La bozza può restare dietro alle altre finestre, ma non ridotta a icona. Non cambiare la bozza durante la prova.", 0x124) != 6 {
		log.note("consent_declined")
		return ""
	}
	log.note("consent_accepted")
	q := demoQueue{endpoint: demoEndpoint, bearer: token, client: demoHTTP()}
	return listenDemo(log, q.listen, func(field string) (func() string, demoPhase) {
		if !allowed() {
			return nil, phaseWindowUnavailable
		}
		d, reason := readyDesk(path, home, q, field, log, allowed)
		if d == nil {
			return nil, reason
		}
		return func() string { return runClaimedDemo(d) }, ""
	}, time.Now, time.Sleep)
}

func readyDesk(path, home string, q demoQueue, expectedField string, log *demoLog, ready func() bool) (*demoDesk, demoPhase) {
	list, err := browse(path, home)
	if err != nil {
		return nil, phaseInventoryFailed
	}
	w, reason := target(list)
	if reason != "" {
		return nil, demoTargetPhase(reason)
	}
	d := &demoDesk{path: path, home: home, target: w, queue: q, field: expectedField, log: log, ready: ready}
	_, why := emptyDemoField(d, w, expectedField)
	if why != "" {
		return nil, why
	}
	return d, ""
}

func runClaimedDemo(d *demoDesk) string {
	if !d.ready() {
		d.log.note("local_guard_blocked")
		return "Nessuna modifica: sessione Windows non accessibile oppure HALT attivo."
	}
	if d.log.failed || d.log.record("claim_requested") != nil {
		return "Nessuna modifica: impossibile registrare il log locale."
	}
	lease, j, err := d.queue.claim()
	if err != nil {
		d.log.networkError(err)
		d.log.note("claim_failed")
		return "Nessuna modifica: accesso alla coda demo non confermato. Controlla rete e postazione pc-demo."
	}
	if lease == nil {
		d.log.note("claim_empty")
		return "Nessuna modifica: nessun job #5 disponibile nella coda demo."
	}
	d.log.note("claim_accepted")
	d.lease = lease
	result, outcome := "Nessuna modifica: il campo ricevuto non coincide con quello verificato nella bozza.", "no_change"
	if j.field() == d.field {
		result, outcome = fillDemoResult(d, d.target, j, d.log.note)
	} else {
		d.log.note("claim_field_changed")
	}
	d.log.note(demoEvent("finish_" + outcome))
	if err := d.queue.finish(lease.Token, outcome); err != nil {
		d.log.networkError(err)
		d.log.note("finish_unconfirmed")
		return result + "\nOmnia non ha confermato la registrazione dell’esito. Non ripetere la prova."
	}
	d.log.note("finish_accepted")
	return result
}

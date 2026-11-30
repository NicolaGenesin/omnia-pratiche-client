//go:build windows && demo_fill

package main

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
	hwnd       uintptr
	field      string
	queue      demoQueue
	lease      *demoEnvelope
	permit     time.Time
}

func activeHWND() uintptr {
	hwnd, _, _ := getForegroundWindow.Call()
	return hwnd
}

func (d demoDesk) sameTarget() error {
	if d.hwnd == 0 || activeHWND() != d.hwnd {
		return errors.New("foreground changed")
	}
	list, err := browse(d.path, d.home)
	if err != nil {
		return err
	}
	w, ok := target(list)
	if !ok || !demoWindow(w) || w != d.target || activeHWND() != d.hwnd {
		return errors.New("target changed")
	}
	return nil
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
	if activeHWND() != d.hwnd {
		return "", errors.New("foreground changed")
	}
	var out struct {
		Ref      string  `json:"ref"`
		Property string  `json:"property"`
		Value    *string `json:"value"`
	}
	if err := observe(d.path, d.home, &out, "get", ref, "--property", "value"); err != nil {
		return "", err
	}
	if out.Ref != ref || out.Property != "value" || out.Value == nil || activeHWND() != d.hwnd {
		return "", errors.New("value unproven")
	}
	return *out.Value, nil
}

func (d *demoDesk) AllowWrite() error {
	if err := d.sameTarget(); err != nil {
		return err
	}
	if d.lease == nil || !time.Now().Add(12*time.Second).Before(d.lease.Expires) {
		return errors.New("lease expired")
	}
	var err error
	d.permit, err = d.queue.authorize(d.lease.Token)
	return err
}

func (d demoDesk) Write(_, value string) error {
	s, err := d.Snapshot()
	if err != nil {
		return err
	}
	field, reason := onlyField(s, d.target, d.field)
	if reason != "" {
		return errors.New("target preflight failed")
	}
	current, err := d.Read(field.ref)
	if err != nil || current != "" {
		return errors.New("field is no longer known empty")
	}
	if activeHWND() != d.hwnd || !time.Now().Add(20*time.Second).Before(d.permit) {
		return errors.New("foreground changed")
	}
	var out any
	return observeInput(d.path, d.home, strings.NewReader(value), &out, "set-value", field.ref, "--stdin", "--timeout-ms", "3000")
}

func runDemo() string {
	path, err := helper()
	if err != nil {
		return "Nessuna modifica: agent-desktop.exe non valido o mancante. Estrai tutto lo ZIP."
	}
	appData, err := os.UserConfigDir()
	if err != nil {
		return "Nessuna modifica: cartella della postazione non disponibile."
	}
	f, err := os.Open(filepath.Join(appData, "OmniaStep2", "station.token"))
	if err != nil {
		return "Nessuna modifica: manca il token di pc-demo in %APPDATA%\\OmniaStep2\\station.token. Non inviare il token in chat."
	}
	b, err := io.ReadAll(io.LimitReader(f, 257))
	_ = f.Close()
	token := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	if err != nil || len(b) > 256 || !demoTokenRE.MatchString(token) {
		return "Nessuna modifica: token di postazione non valido."
	}
	home, err := os.MkdirTemp("", "omnia-demo-fill-")
	if err != nil {
		return "Nessuna modifica: cartella temporanea non disponibile."
	}
	defer os.RemoveAll(home)
	if message("Ascolto della coda Omnia · Richiesta #5\n\nSolo nell'ambiente DEMO di Buffetti, su Passaggio di proprietà aperto in Standby. Verrà tentato solo il campo indicato in dashboard, se è vuoto. Nessun salvataggio o invio.\n\nDopo Sì, usa Avvia prova reale nella dashboard (Richiesta #5 → Pratica), poi porta in primo piano la bozza. Il programma attende il comando dalla dashboard.", 0x124) != 6 {
		return ""
	}
	q := demoQueue{endpoint: demoEndpoint, bearer: token, client: demoHTTP()}
	deadline := time.Now().Add(15 * time.Minute)
	var activeUntil time.Time
	var reason string
	failures := 0
	for time.Now().Before(deadline) {
		state, field, err := q.listen()
		if err != nil {
			failures++
			if failures >= 4 {
				return "Nessuna modifica: ascolto della coda non confermato. Controlla rete, release e token di pc-demo."
			}
		} else {
			failures = 0
			switch state {
			case "prepared": // Explicit action still required in the dashboard.
				activeUntil = time.Time{}
				reason = ""
			case "queued":
				if activeUntil.IsZero() {
					activeUntil = time.Now().Add(75 * time.Second)
				}
				if d, why := readyDesk(path, home, q, field); d != nil {
					return runClaimedDemo(d)
				} else {
					reason = why
				}
				if time.Now().After(activeUntil) {
					return "Job non ritirato. " + reason + ". Porta davanti la bozza e riapri il programma mentre la prova risulta avviata."
				}
			case "leased", "writing":
				return "Nessuna nuova modifica: la prova è già in lavorazione."
			case "none", "no_change", "verified", "expired", "uncertain":
				return "Nessuna nuova modifica: la demo non è più disponibile. Controlla lo stato nella dashboard."
			}
		}
		time.Sleep(2 * time.Second)
	}
	return "Ascolto terminato senza ritirare un job. Riapri il programma per metterlo in ascolto."
}

func readyDesk(path, home string, q demoQueue, expectedField string) (*demoDesk, string) {
	hwnd := activeHWND()
	list, err := browse(path, home)
	w, ok := target(list)
	if err != nil || !ok || !demoWindow(w) || hwnd == 0 || activeHWND() != hwnd {
		return nil, "Buffetti non identificato in primo piano"
	}
	d := &demoDesk{path: path, home: home, target: w, hwnd: hwnd, queue: q, field: expectedField}
	s, err := d.Snapshot()
	if err != nil {
		return nil, "lettura della bozza di Buffetti non riuscita"
	}
	field, why := onlyField(s, w, expectedField)
	if why != "" {
		return nil, why
	}
	value, err := d.Read(field.ref)
	if err != nil || value != "" {
		return nil, fieldLabel(expectedField) + " non risulta un campo di testo vuoto e leggibile"
	}
	return d, ""
}

func runClaimedDemo(d *demoDesk) string {
	lease, j, err := d.queue.claim()
	if err != nil {
		return "Nessuna modifica: accesso alla coda demo non confermato. Controlla rete e postazione pc-demo."
	}
	if lease == nil {
		return "Nessuna modifica: nessun job #5 disponibile nella coda demo."
	}
	d.lease = lease
	result, outcome := "Nessuna modifica: il campo ricevuto non coincide con quello verificato nella bozza.", "no_change"
	if j.field() == d.field {
		result, outcome = fillDemoResult(d, d.target, j)
	}
	if err := d.queue.finish(lease.Token, outcome); err != nil {
		return result + "\nOmnia non ha confermato la registrazione dell’esito. Non ripetere la prova."
	}
	return result
}

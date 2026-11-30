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
	field, reason := onlyBrand(s, d.target)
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
	if message("Scrittura reale dalla coda Omnia · Richiesta #5\n\nSolo nell'ambiente DEMO di Buffetti, su Passaggio di proprietà già aperto in Standby. Verrà tentato solo il campo di testo Marca se vuoto. Nessun salvataggio o invio.\n\nConfermi di essere nella DEMO? Dopo Sì, torna su Buffetti con Alt+Tab e non toccare la maschera.", 0x124) != 6 {
		return ""
	}
	w, err := waitForTarget(path, home)
	if err != nil || !demoWindow(w) {
		return "Nessuna modifica: Buffetti Pratica non identificato in primo piano."
	}
	d := &demoDesk{path: path, home: home, target: w, hwnd: activeHWND(), queue: demoQueue{endpoint: demoEndpoint, bearer: token, client: demoHTTP()}}
	s, err := d.Snapshot()
	if err != nil {
		return "Coda non ritirata: non posso leggere la bozza di Buffetti."
	}
	field, why := onlyBrand(s, w)
	if why != "" {
		return "Coda non ritirata: " + why + "."
	}
	value, err := d.Read(field.ref)
	if err != nil || value != "" {
		return "Coda non ritirata: Marca non risulta un campo di testo vuoto e leggibile."
	}
	lease, j, err := d.queue.claim()
	if err != nil {
		return "Nessuna modifica: accesso alla coda demo non confermato. Controlla rete e postazione pc-demo."
	}
	if lease == nil {
		return "Nessuna modifica: nessun job #5 disponibile nella coda demo."
	}
	d.lease = lease
	result, outcome := fillDemoResult(d, w, j)
	if err := d.queue.finish(lease.Token, outcome); err != nil {
		return result + "\nOmnia non ha confermato la registrazione dell’esito. Non ripetere la prova."
	}
	return result
}

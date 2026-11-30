//go:build demo_fill

package main

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

const runMode = "demo-fill"

const approvedSource = "certificato_conformita"
const vinSource = "carta_circolazione"

var brandRE = regexp.MustCompile(`^[\p{Latin}][\p{Latin} .&'-]{0,38}[\p{Latin}]$`)
var vinRE = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)
var snapshotRE = regexp.MustCompile(`^[A-Za-z0-9_-]{3,64}$`)
var localRefRE = regexp.MustCompile(`^e[1-9][0-9]{0,8}$`)

type demoJob struct {
	Request int    `json:"request_id"`
	Case    string `json:"case_type"`
	Source  string `json:"source"`
	Brand   string `json:"brand,omitempty"`
	VIN     string `json:"vin,omitempty"`
}

func (j demoJob) field() string {
	if j.VIN != "" {
		return "vin"
	}
	return "brand"
}
func (j demoJob) sample() string {
	if j.field() == "vin" {
		return j.VIN
	}
	return j.Brand
}

func fieldLabel(field string) string {
	if field == "vin" {
		return "Numero di telaio"
	}
	return "Marca"
}

func readDemoJob(r io.Reader) (demoJob, error) {
	var j demoJob
	b, err := io.ReadAll(io.LimitReader(r, 1025))
	if err != nil || len(b) > 1024 {
		return j, errors.New("invalid demo job size")
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(&j) != nil || d.Decode(new(any)) != io.EOF || j.Request != 5 || j.Case != "passaggio_proprieta" {
		return demoJob{}, errors.New("invalid demo job")
	}
	if (j.Source == approvedSource && j.VIN == "" && brandRE.MatchString(j.Brand)) || (j.Source == vinSource && j.Brand == "" && vinRE.MatchString(j.VIN)) {
		return j, nil
	}
	return demoJob{}, errors.New("invalid demo sample")
}

func normalized(s string) string {
	s = strings.NewReplacer("à", "a", "’", "'", "&", "", "\u00a0", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(strings.Trim(s, " :*\t\r\n")), " ")
}

func brandLabel(name string) bool {
	switch normalized(name) {
	case "marca", "marca veicolo", "marca del veicolo":
		return true
	}
	return false
}

func matchesField(field, name string) bool {
	if field == "brand" {
		return brandLabel(name)
	}
	if field != "vin" {
		return false
	}
	switch normalized(name) {
	case "telaio", "numero telaio", "numero di telaio", "n. telaio", "n° telaio", "nº telaio", "vin", "telaio (vin)", "numero di telaio (vin)", "(e) telaio", "(e) numero di telaio", "e - numero di telaio", "(e) numero telaio":
		return true
	}
	return false
}

func hasState(n node, values ...string) bool {
	for _, s := range n.States {
		for _, v := range values {
			if s == v {
				return true
			}
		}
	}
	return false
}

func demoWindow(w window) bool {
	return targetIdentity(w) && usableWindow(w)
}

type demoField struct{ ref string }

func onlyField(s snap, expected window, field string) (demoField, demoPhase) {
	if s.IdentityUnproven || s.Window.ID != expected.ID || s.Window.Title != expected.Title || !snapshotRE.MatchString(s.SnapshotID) {
		return demoField{}, phaseSnapshotFailed
	}
	if !s.Complete || s.Truncated || s.Tree.Role == "" {
		return demoField{}, phaseSnapshotFailed
	}
	var fields []node
	var standby []node
	title := normalized(expected.Title)
	isTransfer := strings.Contains(title, "passaggio di proprieta") && !strings.Contains(title, "immatricolazione")
	stack := []node{s.Tree}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.Cut {
			return demoField{}, phaseSnapshotFailed
		}
		if hasState(n, "hidden", "offscreen") {
			continue
		}
		stack = append(stack, n.Children...)
		if (n.Role == "checkbox" || n.Role == "switch") && normalized(n.Name) == "standby" {
			standby = append(standby, n)
		}
		if n.Role == "textfield" && matchesField(field, n.Name) {
			fields = append(fields, n)
		}
		switch n.Role {
		case "window", "dialog", "heading", "statictext", "group":
			if normalized(n.Name) == "passaggio di proprieta" {
				isTransfer = true
			}
		}
	}
	if !isTransfer || strings.Contains(title, "immatricolazione") {
		return demoField{}, phaseWrongForm
	}
	if len(standby) != 1 || !hasState(standby[0], "checked") || hasState(standby[0], "mixed", "indeterminate", "unchecked", "disabled", "unavailable") {
		return demoField{}, phaseStandbyUnverified
	}
	if len(fields) != 1 || hasState(fields[0], "disabled", "unavailable", "readonly", "read-only", "protected", "secure", "password") {
		return demoField{}, phaseFieldUnavailable
	}
	prefix := "@" + s.SnapshotID + ":"
	if !strings.HasPrefix(fields[0].Ref, prefix) || !localRefRE.MatchString(strings.TrimPrefix(fields[0].Ref, prefix)) {
		return demoField{}, phaseFieldUnavailable
	}
	return demoField{fields[0].Ref}, ""
}

type demoReader interface {
	Snapshot() (snap, error)
	Read(string) (string, error)
}

func emptyDemoField(d demoReader, target window, field string) (demoField, demoPhase) {
	s, err := d.Snapshot()
	if err != nil {
		return demoField{}, phaseSnapshotFailed
	}
	f, reason := onlyField(s, target, field)
	if reason != "" {
		return demoField{}, reason
	}
	value, err := d.Read(f.ref)
	if err != nil {
		return demoField{}, phaseFieldUnreadable
	}
	if value != "" {
		return demoField{}, phaseFieldNotEmpty
	}
	return f, ""
}

type demoIO interface {
	demoReader
	AllowWrite() error
	Write(string, string) (attempted bool)
}

// One actual write at most; never clear, retry, click, save or submit.
func fillDemo(d demoIO, target window, j demoJob) string {
	msg, _ := fillDemoResult(d, target, j, func(demoEvent) {})
	return msg
}

func fillDemoResult(d demoIO, target window, j demoJob, note func(demoEvent)) (string, string) {
	field, label, value := j.field(), fieldLabel(j.field()), j.sample()
	if !demoWindow(target) {
		note(demoEvent(phaseWindowUnavailable))
		return "Nessuna modifica: Buffetti Pratica non identificato.", "no_change"
	}
	f, reason := emptyDemoField(d, target, field)
	if reason != "" {
		note(demoEvent(reason))
		return "Nessuna modifica: " + demoLogMessages[demoEvent(reason)], "no_change"
	}
	if err := d.AllowWrite(); err != nil {
		return "Nessuna modifica: bozza cambiata o autorizzazione dalla coda non confermata.", "no_change"
	}
	if !d.Write(f.ref, value) {
		note("write_not_sent")
		// Intent was already recorded. Do not retry or attribute a matching
		// later value to this client when it never invoked the write helper.
		return "Richiesta #5: scrittura non inviata dopo i controlli finali. Non ripetere la prova.", "uncertain"
	}
	// A CLI error may follow delivery. Always read back with a new snapshot,
	// but never retry the write or infer success from the helper's exit code.
	note("readback_started")
	s, err := d.Snapshot()
	if err != nil {
		note(demoEvent(phaseSnapshotFailed))
	} else if f, reason = onlyField(s, target, field); reason != "" {
		note(demoEvent(reason))
	} else if after, err := d.Read(f.ref); err != nil {
		note(demoEvent(phaseFieldUnreadable))
	} else if after == value {
		note("readback_verified")
		if field == "brand" {
			return "Richiesta #5: Marca scritta e riletta in Buffetti. Nessun salvataggio o invio eseguito dal client.", "verified"
		}
		return "Richiesta #5: numero di telaio scritto e riletto in Buffetti. Nessun salvataggio o invio eseguito dal client.", "verified"
	}
	note("readback_unconfirmed")
	return "Richiesta #5: scrittura tentata ma non confermata. Controlla " + label + " e Standby nella bozza; non ripetere la prova e non salvare.", "uncertain"
}

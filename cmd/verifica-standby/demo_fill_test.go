//go:build demo_fill

package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func demoFixture() (window, snap) {
	w := targetFixture()
	w.Title = "Passaggio di proprietà"
	s := snap{SnapshotID: "snap-1", Complete: true, Window: w, Tree: node{Role: "window", Children: []node{
		{Role: "checkbox", Name: "&Standby", States: []string{"checked"}},
		{Role: "textfield", Ref: "@snap-1:e9", Name: "Marca del veicolo:"},
	}}}
	return w, s
}

type demoFake struct {
	s                 snap
	after             snap
	prior, next       string
	readErr, guardErr error
	suppressWrite     bool
	calls             []string
}

func (f *demoFake) Snapshot() (snap, error) {
	f.calls = append(f.calls, "snapshot")
	if len(f.calls) > 1 {
		return f.after, nil
	}
	return f.s, nil
}
func (f *demoFake) Read(ref string) (string, error) {
	f.calls = append(f.calls, "read:"+ref)
	if len(f.calls) > 2 {
		return f.next, f.readErr
	}
	return f.prior, f.readErr
}
func (f *demoFake) AllowWrite() error { f.calls = append(f.calls, "guard"); return f.guardErr }
func (f *demoFake) Write(ref, v string) bool {
	if f.suppressWrite {
		return false
	}
	f.calls = append(f.calls, "write:"+ref+":"+v)
	return true
}

func TestDemoSetup(t *testing.T) {
	const job = `{"request_id":5,"case_type":"passaggio_proprieta","source":"certificato_conformita","brand":"Marchio Fittizio"}`
	if _, err := readDemoJob(strings.NewReader(job)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(job, "5", "6", 1), strings.Replace(job, "certificato_conformita", "libretto", 1), strings.Replace(job, "Marchio Fittizio", "X12345", 1), strings.TrimSuffix(job, "}") + `,"extra":true}`, job + job} {
		if _, err := readDemoJob(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted invalid payload")
		}
	}
}

func TestDemoWritesOnceThenReadsNewRef(t *testing.T) {
	w, s := demoFixture()
	_, a := demoFixture()
	a.SnapshotID = "snap-2"
	a.Tree.Children[1].Ref = "@snap-2:e4"
	d := &demoFake{s: s, after: a, next: "Marca Fittizia"}
	msg := fillDemo(d, w, demoJob{Brand: "Marca Fittizia"})
	want := []string{"snapshot", "read:@snap-1:e9", "guard", "write:@snap-1:e9:Marca Fittizia", "snapshot", "read:@snap-2:e4"}
	if !strings.Contains(msg, "scritta e riletta") || !reflect.DeepEqual(want, d.calls) {
		t.Fatalf("unexpected outcome: %s %v", msg, d.calls)
	}
	d = &demoFake{s: s, after: a}
	msg = fillDemo(d, w, demoJob{Brand: "Marca Fittizia"})
	if !strings.Contains(msg, "tentata ma non confermata") || !reflect.DeepEqual(want, d.calls) {
		t.Fatalf("unexpected outcome: %s %v", msg, d.calls)
	}
}

func TestVINSampleOnlyWritesVIN(t *testing.T) {
	const vin = "ZZZ00000000000000"
	const raw = `{"request_id":5,"case_type":"passaggio_proprieta","source":"carta_circolazione","vin":"` + vin + `"}`
	j, err := readDemoJob(strings.NewReader(raw))
	if err != nil || j.field() != "vin" || j.sample() != vin {
		t.Fatal("VIN sample invalid")
	}
	for _, bad := range []string{strings.Replace(raw, vin, "IZZZ0000000000000", 1), strings.Replace(raw, vin, strings.ToLower(vin), 1), strings.Replace(raw, "carta_circolazione", "certificato_conformita", 1), strings.TrimSuffix(raw, "}") + `,"brand":"Test"}`} {
		if _, err := readDemoJob(strings.NewReader(bad)); err == nil {
			t.Fatal("invalid sample accepted")
		}
	}
	w, s := demoFixture()
	_, after := demoFixture()
	s.Tree.Children = append(s.Tree.Children, node{Role: "textfield", Name: "Numero di telaio", Ref: "@snap-1:e10"}, node{Role: "textfield", Name: "Targa", Ref: "@snap-1:e11"})
	after.SnapshotID = "snap-2"
	after.Tree.Children = append(after.Tree.Children, node{Role: "textfield", Name: "VIN", Ref: "@snap-2:e2"})
	d := &demoFake{s: s, after: after, next: vin}
	log := newTestDemoLog(t)
	msg, outcome := fillDemoResult(d, w, j, log.note)
	want := []string{"snapshot", "read:@snap-1:e10", "guard", "write:@snap-1:e10:" + vin, "snapshot", "read:@snap-2:e2"}
	if outcome != "verified" || strings.Contains(msg, vin) || !reflect.DeepEqual(d.calls, want) {
		t.Fatal("VIN field, readback, or privacy failed")
	}
	text := readTestDemoLog(t, log)
	if strings.Contains(text, vin) || strings.Contains(text, "@snap-") || !strings.Contains(text, "[readback_verified]") {
		t.Fatal("readback value was logged or its status is missing")
	}
	for _, label := range []string{"Targa", "Numero telaio sostituito", "Marca", "Telaio rimorchio"} {
		if matchesField("vin", label) {
			t.Fatal("unsafe field matched", label)
		}
	}
}

func TestDemoFailsBeforeAnyWrite(t *testing.T) {
	for _, tc := range []struct {
		label  string
		change func(*window, *demoFake)
	}{
		{"non Buffetti", func(w *window, f *demoFake) { w.App = "Notepad" }},
		{"wrong case", func(w *window, f *demoFake) { w.Title = "Nuova immatricolazione"; f.s.Window.Title = w.Title }},
		{"wrong window", func(w *window, f *demoFake) { f.s.Window.ID = "w-44" }},
		{"incomplete", func(w *window, f *demoFake) { f.s.Truncated = true }},
		{"standby not checked", func(w *window, f *demoFake) { f.s.Tree.Children[0].States = nil }},
		{"multiple standby", func(w *window, f *demoFake) { f.s.Tree.Children = append(f.s.Tree.Children, f.s.Tree.Children[0]) }},
		{"multiple fields", func(w *window, f *demoFake) { f.s.Tree.Children = append(f.s.Tree.Children, f.s.Tree.Children[1]) }},
		{"not a text input", func(w *window, f *demoFake) { f.s.Tree.Children[1].Role = "combobox" }},
		{"stale ref", func(w *window, f *demoFake) { f.s.Tree.Children[1].Ref = "@stale:e9" }},
		{"not empty", func(w *window, f *demoFake) { f.prior = "esistente" }},
		{"not readable", func(w *window, f *demoFake) { f.readErr = errors.New("not readable") }},
		{"guard failed", func(w *window, f *demoFake) { f.guardErr = errors.New("guard failed") }},
	} {
		t.Run(tc.label, func(t *testing.T) {
			w, s := demoFixture()
			f := &demoFake{s: s}
			tc.change(&w, f)
			out := fillDemo(f, w, demoJob{Brand: "Marca Fittizia"})
			if !strings.HasPrefix(out, "Nessuna modifica") || strings.Contains(strings.Join(f.calls, ","), "write") {
				t.Fatalf("unexpected %s %v", out, f.calls)
			}
		})
	}
}

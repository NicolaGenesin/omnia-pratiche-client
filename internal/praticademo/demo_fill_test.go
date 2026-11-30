package praticademo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
)

const fixtureVIN = "ZZZ00000000000000"

func vinFixture() (window, snap) {
	w := targetFixture()
	w.Title = "Passaggio di proprietà"
	s := snap{SnapshotID: "snap-1", Complete: true, Window: w, Tree: node{Role: "window", Children: []node{
		{Role: "checkbox", Name: "&Standby", States: []string{"checked"}},
		{Role: "textfield", Ref: "@snap-1:e9", Name: "Numero di telaio:"},
		{Role: "textfield", Ref: "@snap-1:e8", Name: "Targa"},
	}}}
	return w, s
}

func TestVINSelectionFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		phase  Phase
		change func(*snap)
	}{
		{"wrong window", SnapshotFailed, func(s *snap) { s.Window.ID = "w-43" }},
		{"unknown identity", SnapshotFailed, func(s *snap) { s.IdentityUnproven = true }},
		{"incomplete", SnapshotFailed, func(s *snap) { s.Truncated = true }},
		{"wrong case", WrongForm, func(s *snap) { s.Window.Title = "Nuova immatricolazione" }},
		{"not checked", StandbyUnverified, func(s *snap) { s.Tree.Children[0].States = nil }},
		{"mixed check", StandbyUnverified, func(s *snap) { s.Tree.Children[0].States = []string{"checked", "mixed"} }},
		{"ambiguous standby", StandbyUnverified, func(s *snap) { s.Tree.Children = append(s.Tree.Children, s.Tree.Children[0]) }},
		{"ambiguous VIN", FieldUnavailable, func(s *snap) { s.Tree.Children = append(s.Tree.Children, s.Tree.Children[1]) }},
		{"wrong control", FieldUnavailable, func(s *snap) { s.Tree.Children[1].Role = "combobox" }},
		{"stale ref", FieldUnavailable, func(s *snap) { s.Tree.Children[1].Ref = "@stale:e9" }},
		{"read-only", FieldUnavailable, func(s *snap) { s.Tree.Children[1].States = []string{"readonly"} }},
		{"field not visible", FieldUnavailable, func(s *snap) { s.Tree.Children[1].States = []string{"offscreen"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, s := vinFixture()
			tc.change(&s)
			if tc.phase == WrongForm {
				w = s.Window
			}
			if _, got, _ := inspectForm(s, w); got != tc.phase {
				t.Fatalf("got %q, want %q", got, tc.phase)
			}
		})
	}
	for _, name := range []string{"Targa", "Numero telaio sostituito", "Marca", "Telaio rimorchio"} {
		if matchesVIN(name) {
			t.Fatal("unsafe field matched", name)
		}
	}
}

func TestDraftCommandsAndLiveReadback(t *testing.T) {
	for _, scenario := range []string{"verified despite helper error", "blocked", "failed start", "changed window", "not empty", "unreadable", "reused snapshot"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			w, before := vinFixture()
			_, after := vinFixture()
			if scenario != "reused snapshot" {
				after.SnapshotID = "snap-2"
				after.Tree.Children[1].Ref = "@snap-2:e4"
			}
			var ops []string
			started := false
			lists := 0
			d := desktop{command: func(_ context.Context, input io.Reader, out any, permit func() bool, args ...string) (bool, error) {
				ops = append(ops, args[0])
				s := before
				if started {
					s = after
				}
				var payload any
				switch args[0] {
				case "list-windows":
					lists++
					current := w
					if scenario == "changed window" && lists == 4 {
						current.Instance = "reopened"
					}
					payload = []window{current}
				case "snapshot":
					if !reflect.DeepEqual(args[1:], []string{"--window-id", w.ID, "--timeout-ms", "10000"}) {
						t.Fatal("not a targeted background snapshot")
					}
					payload = s
				case "get":
					if !reflect.DeepEqual(args[1:], []string{s.Tree.Children[1].Ref, "--property", "value"}) {
						t.Fatal("not a fresh VIN reference")
					}
					value := ""
					if started || scenario == "not empty" {
						value = fixtureVIN
					}
					m := map[string]string{"ref": args[1], "property": "value", "value": value}
					if scenario == "unreadable" {
						delete(m, "value")
					}
					payload = m
				case "set-value":
					if permit == nil || started || !reflect.DeepEqual(args[1:], []string{"@snap-1:e9", "--stdin", "--timeout-ms", "3000"}) {
						t.Fatal("bad or repeated write command")
					}
					if data, err := io.ReadAll(input); err != nil || string(data) != fixtureVIN {
						t.Fatal("VIN not delivered exactly on stdin")
					}
					if !permit() || scenario == "failed start" {
						return false, errors.New("not started")
					}
					started = true
					return true, errors.New("helper reported failure after sending write")
				default:
					t.Fatalf("unexpected command: %s", args[0])
				}
				b, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				return true, json.Unmarshal(b, out)
			}}
			target, why := d.Select(ctx)
			if why != "" {
				t.Fatal(why)
			}
			why = target.CheckEmptyVIN(ctx)
			wantPhase := map[string]Phase{"changed window": WindowUnavailable, "not empty": FieldNotEmpty, "unreadable": FieldUnreadable}[scenario]
			if why != wantPhase {
				t.Fatalf("invalid preflight: %q, want %q", why, wantPhase)
			}
			wantStarted := wantPhase == "" && scenario != "blocked" && scenario != "failed start"
			if got := target.TrySetVIN(ctx, fixtureVIN, func() bool { return scenario != "blocked" }); got != wantStarted || started != wantStarted {
				t.Fatal("incorrect invocation disposition")
			}
			if wantStarted {
				if verified := target.VerifyVIN(ctx, fixtureVIN); verified != (scenario != "reused snapshot") {
					t.Fatal("incorrect readback disposition")
				}
			}
			prior := len(ops)
			if target.TrySetVIN(ctx, fixtureVIN, func() bool { return true }) || len(ops) != prior {
				t.Fatal("second invocation or use of an invalid reference")
			}
		})
	}
}

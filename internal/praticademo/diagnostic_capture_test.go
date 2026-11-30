package praticademo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func diagnosticFixtureWindow(id string) window {
	visible, minimized := true, false
	return window{ID: id, PID: 12345, Instance: "PRIVATE-OWNER", Accessible: true, Visible: &visible,
		Minimized: &minimized, Title: "PRIVATE-TITLE", App: "Prauto.exe"}
}

func diagnosticFixtureSnapshot(w window) snap {
	return snap{SnapshotID: "PRIVATE-SNAP", Complete: true, Window: window{ID: w.ID, Title: w.Title}, Tree: node{Role: "window"}}
}

func diagnosticFixtureDesktop(t *testing.T, run func(any, []string) error) desktop {
	t.Helper()
	return desktop{command: func(_ context.Context, input io.Reader, out any, permit func() bool, args ...string) (bool, error) {
		if input != nil || permit != nil || len(args) == 0 || (args[0] != "snapshot" && args[0] != "list-windows") {
			t.Fatalf("capture made a non-observation invocation: %q", args)
		}
		return true, run(out, args)
	}}
}

func TestCaptureDiagnosticRedactsRawUIAndIgnoresFocus(t *testing.T) {
	form, menu := diagnosticFixtureWindow("w-2"), diagnosticFixtureWindow("w-10")
	browser, legacy := diagnosticFixtureWindow("w-9"), diagnosticFixtureWindow("w-11")
	browser.App, legacy.App = "chrome.exe", "pratica.exe"
	var allOps []string
	sample := func(focused bool, suffix string) ([][5]int, string) {
		t.Helper()
		d := diagnosticFixtureDesktop(t, func(out any, args []string) error {
			allOps = append(allOps, strings.Join(args, " "))
			if args[0] == "list-windows" {
				form.Focused, menu.Focused = focused, !focused
				if focused {
					*out.(*[]window) = []window{form, legacy, menu, browser}
				} else {
					*out.(*[]window) = []window{menu, browser, form, legacy}
				}
				focused = !focused // exercise focus/order changes even during verification
				return nil
			}
			switch args[2] {
			case form.ID:
				// Fixture uses pinned envelope and snapshot field names. Include
				// tokens that could otherwise escape through every sensitive field.
				raw := fmt.Sprintf(`{"ok":true,"command":"snapshot","data":{"complete":true,"snapshot_id":"PRIVATE-SNAP","app":"Prauto.exe","window":{"id":"w-2","title":"PRIVATE-TITLE"},"tree":{"role":"window","name":"VIN","ref_id":"PRIVATE-ROOT-REF","children":[{"role":"group","name":"Passaggio di proprietà","children":[{"role":"checkbox","name":"Standby","states":["checked",%q]},{"role":"textfield","name":"VIN","value":"PRIVATE-VALUE-%s","ref_id":"PRIVATE-EDIT-REF","native_id":"PRIVATE-NATIVE","automation_id":"PRIVATE-AUTOMATION","bounds":{"x":12345,"y":99999},"states":["readonly","required",%q]},{"role":"checkbox","name":"Standby: PRIVATE-NAME-%s","states":["checked","selected","expanded","offscreen","PRIVATE-STATE"]},{"role":"PRIVATE-ROLE","name":"PRIVATE-NAME-%s","description":"PRIVATE-DESC"},{"role":"statictext","name":"Standby "},{"role":"button","name":"VIN"}]},{"role":"dialog","name":"Passaggio di proprietà"}]}}}`, suffix, suffix, suffix, suffix, suffix)
				return decodeResponse([]byte(raw), "snapshot", out)
			case menu.ID:
				*out.(*snap) = diagnosticFixtureSnapshot(menu)
				return nil
			default:
				t.Fatal("scoped snapshot was sent to an unrelated image")
				return nil
			}
		})
		return captureDiagnostic(context.Background(), d)
	}
	rows, state := sample(true, "focused")
	later, laterState := sample(false, "other")
	want := [][5]int{
		{1, -2, 0, 0, 0}, {1, -1, 1, 0, 0}, {1, 0, 3, 3, 0}, {1, 1, 8, 1, 16}, {1, 1, 6, 2, 12},
		{1, 1, 8, 0, 1}, {1, 1, 0, 0, 0}, {1, 1, 4, 0, 0}, {1, 1, 7, 0, 0}, {1, 0, 2, 0, 0},
		{2, -2, 0, 0, 0}, {2, -1, 1, 0, 0},
	}
	if state != "ready" || laterState != state || !reflect.DeepEqual(rows, want) || !reflect.DeepEqual(later, rows) {
		t.Fatalf("unstable or unsanitized capture: %q %v; %q %v", state, rows, laterState, later)
	}
	serialized, err := json.Marshal(rows)
	if err != nil || strings.ContainsAny(string(serialized), `"`) || strings.Contains(string(serialized), "12345") || strings.Contains(string(serialized), "99999") {
		t.Fatalf("raw metadata escaped into diagnostic rows: len=%d, error=%v", len(serialized), err)
	}
	captureOps := []string{"list-windows", "snapshot --window-id w-2 --timeout-ms 3000", "list-windows", "snapshot --window-id w-10 --timeout-ms 3000", "list-windows"}
	if !reflect.DeepEqual(allOps, append(captureOps, captureOps...)) {
		t.Fatalf("unexpected command sequence: %q", allOps)
	}
}

func TestCaptureDiagnosticCompleteRetryAndPartialTree(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*snap) error
		want   [][5]int
		state  string
	}{
		{"recovers", func(*snap) error { return nil }, [][5]int{{1, -2, 0, 0, 0}, {1, -1, 1, 0, 0}}, "ready"},
		{"still unproven", func(s *snap) error { s.IdentityUnproven = true; return nil }, [][5]int{{1, -2, 8, 0, 0}, {1, -1, 1, 0, 0}}, "incomplete"},
		{"missing descendants", func(s *snap) error { n := uint32(2); s.Tree.ChildrenCount = &n; return nil }, [][5]int{{1, -2, 9, 0, 0}, {1, -1, 1, 0, 64}}, "incomplete"},
		{"failed retry retains flagged tree", func(*snap) error { return diagnosticCode("PERM_DENIED") }, [][5]int{{1, -2, 8, 0, 0}, {1, -1, 1, 0, 0}, {1, 0, 3, 0, 64}}, "incomplete"},
		{"wrong window", func(s *snap) error { s.Window.ID = "w-99"; return nil }, [][5]int{{1, -2, 4, 0, 0}}, "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := diagnosticFixtureWindow("w-2")
			var ops []string
			d := diagnosticFixtureDesktop(t, func(out any, args []string) error {
				ops = append(ops, strings.Join(args, " "))
				if args[0] == "list-windows" {
					*out.(*[]window) = []window{w}
					return nil
				}
				s := diagnosticFixtureSnapshot(w)
				if len(args) == 5 {
					s.IdentityUnproven = true
					s.Complete = false
					s.Tree.Children = []node{{Role: "group", Cut: true}}
				} else if err := tc.change(&s); err != nil {
					return err
				}
				*out.(*snap) = s
				return nil
			})
			rows, state := captureDiagnostic(context.Background(), d)
			if state != tc.state || !reflect.DeepEqual(rows, tc.want) {
				t.Fatalf("got %q %v, want %q %v", state, rows, tc.state, tc.want)
			}
			wantOps := []string{"list-windows", "snapshot --window-id w-2 --timeout-ms 10000", "list-windows", "snapshot --window-id w-2 --timeout-ms 12000 --max-depth 50", "list-windows"}
			if !reflect.DeepEqual(ops, wantOps) {
				t.Fatalf("unexpected operations: %q", ops)
			}
		})
	}
}

func TestCaptureDiagnosticRetriesShallowCountAndTimeout(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		w := diagnosticFixtureWindow("w-2")
		reads := 0
		d := diagnosticFixtureDesktop(t, func(out any, args []string) error {
			if args[0] == "list-windows" {
				*out.(*[]window) = []window{w}
				return nil
			}
			reads++
			s := diagnosticFixtureSnapshot(w)
			if reads == 1 {
				if timeout {
					return diagnosticCode("TIMEOUT")
				}
				// The pinned adapter can omit descendants at its logical
				// depth boundary without clearing complete or setting Cut.
				count := uint32(1)
				s.Tree.ChildrenCount = &count
			} else if !reflect.DeepEqual(args, []string{"snapshot", "--window-id", w.ID, "--timeout-ms", "12000", "--max-depth", "50"}) {
				t.Fatalf("unexpected fallback scope: %q", args)
			}
			*out.(*snap) = s
			return nil
		})
		rows, state := captureDiagnostic(context.Background(), d)
		if state != "ready" || reads != 2 || !reflect.DeepEqual(rows, [][5]int{{1, -2, 0, 0, 0}, {1, -1, 1, 0, 0}}) {
			t.Fatalf("timeout=%t: got %q with %d reads and rows %v", timeout, state, reads, rows)
		}
	}
}

func TestCaptureDiagnosticSuppressesUnconfirmedInventory(t *testing.T) {
	first := diagnosticFixtureWindow("w-2")
	changed := first
	changed.Instance = "NEW-OWNER"
	duplicate := first
	overflow := diagnosticFixtureWindow("w-18446744073709551616")
	unrelated := first
	unrelated.App = "Prauto.exe copy"
	tooMany := []window{first}
	for i := 3; i <= 8; i++ {
		tooMany = append(tooMany, diagnosticFixtureWindow(fmt.Sprintf("w-%d", i)))
	}
	for _, tc := range []struct {
		name      string
		initial   []window
		recheck   []window
		cancel    bool
		wantReads int
		wantState string
	}{
		{"no target", []window{unrelated}, nil, false, 0, "incomplete"},
		{"duplicate", []window{first, duplicate}, nil, false, 0, "incomplete"},
		{"out of range handle", []window{overflow}, nil, false, 0, "incomplete"},
		{"too many", tooMany, nil, false, 0, "incomplete"},
		{"owner changed", []window{first}, []window{changed}, false, 1, "incomplete"},
		{"canceled during read", []window{first}, nil, true, 1, "paused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			lists, reads := 0, 0
			d := diagnosticFixtureDesktop(t, func(out any, args []string) error {
				if args[0] == "list-windows" {
					lists++
					if lists == 1 {
						*out.(*[]window) = tc.initial
					} else {
						*out.(*[]window) = tc.recheck
					}
					return nil
				}
				reads++
				if tc.cancel {
					cancel()
				}
				*out.(*snap) = diagnosticFixtureSnapshot(first)
				return nil
			})
			rows, state := captureDiagnostic(ctx, d)
			if len(rows) != 0 || state != tc.wantState || reads != tc.wantReads {
				t.Fatalf("got %q, reads=%d, rows=%d", state, reads, len(rows))
			}
		})
	}
}

func TestCaptureDiagnosticBoundsAndUnavailableWindows(t *testing.T) {
	var windows []window
	for _, id := range []string{"w-12", "w-3", "w-10", "w-5", "w-9", "w-8"} {
		windows = append(windows, diagnosticFixtureWindow(id))
	}
	windows[0].Instance = ""      // slot 6 (unconfirmed owner)
	windows[2].Accessible = false // slot 5 (unavailable)
	var reads []string
	d := diagnosticFixtureDesktop(t, func(out any, args []string) error {
		if args[0] == "list-windows" {
			*out.(*[]window) = windows
			return nil
		}
		reads = append(reads, args[2])
		for _, w := range windows {
			if w.ID != args[2] {
				continue
			}
			s := diagnosticFixtureSnapshot(w)
			if w.ID == "w-3" {
				s.Tree.Children = []node{{Role: "group", Children: make([]node, maxDiagnosticRows)}, {Role: "group"}}
				for i := range s.Tree.Children[0].Children {
					s.Tree.Children[0].Children[i].Role = "statictext"
				}
			}
			*out.(*snap) = s
			return nil
		}
		t.Fatal("unexpected HWND")
		return nil
	})
	rows, state := captureDiagnostic(context.Background(), d)
	if len(rows) != 1536 || state != "incomplete" || !reflect.DeepEqual(reads, []string{"w-3", "w-5", "w-8", "w-9"}) {
		t.Fatalf("got %q reads=%v rows=%d", state, reads, len(rows))
	}
	if rows[0] != [5]int{1, -2, 10, 0, 0} || rows[1] != [5]int{1, -1, 1, 0, 64} || rows[2] != [5]int{1, 0, 3, 0, 64} {
		t.Fatalf("omitted branches not marked: %v", rows[:3])
	}
	for _, r := range rows[3 : len(rows)-8] {
		if r != [5]int{1, 1, 4, 0, 0} {
			t.Fatalf("window-local parent index not preserved: %v", r)
		}
	}
	wantEnd := [][5]int{{2, -2, 0, 0, 0}, {2, -1, 1, 0, 0}, {3, -2, 0, 0, 0}, {3, -1, 1, 0, 0}, {4, -2, 0, 0, 0}, {4, -1, 1, 0, 0}, {5, -2, 1, 0, 0}, {6, -2, 2, 0, 0}}
	if !reflect.DeepEqual(rows[len(rows)-len(wantEnd):], wantEnd) {
		t.Fatalf("later windows missing or wrong order: %v", rows[len(rows)-len(wantEnd):])
	}
}

package praticademo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"
)

func TestMultiplePrautoWindows(t *testing.T) {
	for _, tc := range []struct {
		name, behavior string
		want           Phase
	}{
		{"background form and foreground menu", "menu", ""},
		{"two forms", "second", WindowAmbiguous},
		{"second form without Standby checked", "unchecked", WindowAmbiguous},
		{"potential form hidden inside another window", "hidden", WindowAmbiguous},
		{"unreadable competitor", "error", SnapshotFailed},
		{"incomplete competitor", "partial", SnapshotFailed},
		{"only form has unchecked Standby", "standby", StandbyUnverified},
		{"competitor changes after first local preflight", "change", ""},
		{"new window appears before writing", "new window", ""},
		{"new window appears during live read", "racing", WindowUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			form, _ := vinFixture()
			other := form
			other.ID, other.Title, other.Focused = "w-43", "Pratica - Menu", true
			third := other
			third.ID = "w-44"
			var lists, snaps, sets int
			var openedSecond, extraWindow bool
			var latestID, currentRef string
			ui := desktop{command: func(_ context.Context, input io.Reader, out any, permit func() bool, args ...string) (bool, error) {
				switch args[0] {
				case "list-windows":
					lists++
					formNow, otherNow := form, other
					formNow.Focused, otherNow.Focused = lists%2 == 0, lists%2 != 0
					all := []window{formNow, otherNow}
					if lists%2 == 0 {
						all[0], all[1] = all[1], all[0]
					}
					if extraWindow || tc.behavior == "racing" && lists >= 4 {
						all = append(all, third)
					}
					*out.(*[]window) = all
				case "snapshot":
					if input != nil || permit != nil || (len(args) != 5 && len(args) != 7) || args[1] != "--window-id" || args[3] != "--timeout-ms" {
						t.Fatal("snapshot not scoped to a window")
					}
					if len(args) == 7 && (args[4] != "12000" || args[5] != "--max-depth" || args[6] != "50") {
						t.Fatal("unexpected complete read parameters")
					}
					snaps++
					id := fmt.Sprintf("snap-%d", snaps)
					latestID = args[2]
					var s snap
					switch latestID {
					case form.ID:
						_, s = vinFixture()
						currentRef = "@" + id + ":e9"
						s.Tree.Children[1].Ref = currentRef
						if tc.behavior == "standby" {
							s.Tree.Children[0].States = []string{"unchecked"}
						}
					case other.ID:
						if tc.behavior == "error" {
							return true, errors.New("test snapshot failure")
						}
						s = snap{Complete: true, Truncated: tc.behavior == "partial", Window: other, Tree: node{Role: "window"}}
						if openedSecond || tc.behavior == "second" || tc.behavior == "unchecked" {
							s.Tree.Children = []node{
								{Role: "heading", Name: "Passaggio di proprietà"},
								{Role: "checkbox", Name: "Standby", States: []string{"unchecked"}},
								{Role: "textfield", Name: "VIN", Ref: "@" + id + ":e5"},
							}
							if tc.behavior == "second" {
								s.Tree.Children[1].States = []string{"checked"}
							}
						}
						if tc.behavior == "hidden" {
							s.Tree.Children = []node{{Role: "group", States: []string{"offscreen"}, Children: []node{{Role: "textfield", Name: "VIN"}}}}
						}
					default:
						t.Fatal("observed a window outside the selection")
					}
					s.SnapshotID = id
					*out.(*snap) = s
				case "get":
					if latestID != form.ID || !reflect.DeepEqual(args[1:], []string{currentRef, "--property", "value"}) {
						t.Fatal("read from a competitor or a stale ref")
					}
					value := ""
					if sets > 0 {
						value = fixtureVIN
					}
					// Use the wire format to check the same decoding contract.
					raw := fmt.Sprintf(`{"ok":true,"command":"get","data":{"ref":%q,"property":"value","value":%q}}`, currentRef, value)
					return true, decodeResponse([]byte(raw), "get", out)
				case "set-value":
					b, err := io.ReadAll(input)
					if permit == nil || !permit() || err != nil || string(b) != fixtureVIN || latestID != form.ID || args[1] != currentRef || sets != 0 {
						t.Fatal("unsafe write invocation")
					}
					sets++
				default:
					t.Fatal("unexpected helper command", args[0])
				}
				return true, nil
			}}
			d, p := ui.Select(ctx)
			if p != "" {
				t.Fatal(p)
			}
			if got := d.CheckEmptyVIN(ctx); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.behavior == "change" {
				openedSecond = true
				if got := d.CheckEmptyVIN(ctx); got != WindowAmbiguous {
					t.Fatalf("recheck missed competitor: %q", got)
				}
			}
			extraWindow = tc.behavior == "new window"
			wantWrite := tc.behavior == "menu"
			if got := d.TrySetVIN(ctx, fixtureVIN, func() bool { return true }); got != wantWrite || (sets == 1) != wantWrite {
				t.Fatal("wrong write disposition")
			}
			if wantWrite && !d.VerifyVIN(ctx, fixtureVIN) {
				t.Fatal("missing fresh readback from selected form")
			}
			if d.TrySetVIN(ctx, fixtureVIN, func() bool { return true }) {
				t.Fatal("second write invocation")
			}
		})
	}
}

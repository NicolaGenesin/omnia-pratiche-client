package praticademo

import (
	"context"
	"io"
	"reflect"
	"testing"
)

func TestUnprovenIdentityRequiresFreshCompleteRead(t *testing.T) {
	for _, tc := range []struct {
		name      string
		want      Phase
		full, get int
	}{
		{"recovered", "", 1, 1},
		{"still unproven", SnapshotFailed, 1, 0},
		{"still incomplete", SnapshotFailed, 1, 0},
		{"changed owner", WindowUnavailable, 0, 0},
		{"wrong window", SnapshotFailed, 0, 0},
		{"wrong complete window", SnapshotFailed, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, s := vinFixture()
			var lists, full, gets int
			ui := desktop{command: func(_ context.Context, input io.Reader, out any, permit func() bool, args ...string) (bool, error) {
				if input != nil || permit != nil {
					t.Fatal("preflight must not write")
				}
				switch args[0] {
				case "list-windows":
					lists++
					live := w
					if lists >= 3 && tc.name == "changed owner" {
						live.Instance = "reopened"
					}
					*out.(*[]window) = []window{live}
				case "snapshot":
					got := s
					if len(args) == 5 {
						got.IdentityUnproven = true
						got.SnapshotID = "unproven-1"
						if tc.name == "wrong window" {
							got.Window.ID = "w-43"
						}
					} else {
						full++
						if !reflect.DeepEqual(args, []string{"snapshot", "--window-id", w.ID, "--timeout-ms", "12000", "--max-depth", "50"}) {
							t.Fatal("complete read was not scoped to the same window and budget")
						}
						got.IdentityUnproven = tc.name == "still unproven"
						got.Truncated = tc.name == "still incomplete"
						if tc.name == "wrong complete window" {
							got.Window.ID = "w-43"
						}
					}
					*out.(*snap) = got
				case "get":
					gets++
					if full != 1 || args[1] != "@snap-1:e9" {
						t.Fatal("used an unproven reference")
					}
					return true, decodeResponse([]byte(`{"ok":true,"command":"get","data":{"ref":"@snap-1:e9","property":"value","value":""}}`), "get", out)
				default:
					t.Fatal("unexpected UI operation", args[0])
				}
				return true, nil
			}}
			ctx := context.Background()
			d, p := ui.Select(ctx)
			if p != "" {
				t.Fatal(p)
			}
			if p = d.CheckEmptyVIN(ctx); p != tc.want || full != tc.full || gets != tc.get {
				t.Fatalf("phase=%q, complete reads=%d, value reads=%d", p, full, gets)
			}
		})
	}
}

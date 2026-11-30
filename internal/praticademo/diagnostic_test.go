package praticademo

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestProbeReportsOnlyClosedCodesAndDoesNotReadValues(t *testing.T) {
	form, s := vinFixture()
	menu := form
	menu.ID, menu.Title = "w-43", "Confidential window title"
	var operations []string
	d := desktop{command: func(_ context.Context, input io.Reader, out any, permit func() bool, args ...string) (bool, error) {
		if input != nil || permit != nil {
			t.Fatal("diagnostic passed input or a write permit")
		}
		operations = append(operations, strings.Join(args, " "))
		switch args[0] {
		case "list-windows":
			*out.(*[]window) = []window{form, menu}
		case "snapshot":
			if args[2] == menu.ID {
				return true, helperFailure([]byte(`{"ok":false,"command":"snapshot","error":{"code":"PERM_DENIED","message":"Confidential window title","details":{"value":"synthetic-private-VIN"}}}`), "snapshot")
			}
			copy := s
			switch {
			case args[4] == "3000":
				return true, helperFailure([]byte(`{"ok":false,"command":"snapshot","error":{"code":"TIMEOUT"}}`), "snapshot")
			case len(args) == 5:
				copy.Truncated = true
			}
			*out.(*snap) = copy
		default:
			t.Fatal("non-observation command invoked")
		}
		return true, nil
	}}
	const want = "finestre=2 | F1=TIMEOUT/tempo=tree_incomplete/profondita=maschera_standby_vin_visibili | F2=PERM_DENIED"
	if got := diagnose(context.Background(), d); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if wantOps := []string{"list-windows", "snapshot --window-id w-42 --timeout-ms 3000", "snapshot --window-id w-42 --timeout-ms 10000", "snapshot --window-id w-42 --timeout-ms 10000 --max-depth 24", "snapshot --window-id w-43 --timeout-ms 3000", "list-windows"}; !reflect.DeepEqual(operations, wantOps) {
		t.Fatalf("unexpected calls: %v", operations)
	}
}

func TestDiagnosticCommandCannotRequestInput(t *testing.T) {
	run := observationOnly(func(context.Context, io.Reader, any, func() bool, ...string) (bool, error) {
		t.Fatal("unsafe helper invocation reached launcher")
		return false, nil
	})
	for _, args := range [][]string{{}, {"set-value", "@abc:e1", "--stdin"}, {"get", "@abc:e1", "--property", "value"}, {"screenshot"}, {"snapshot"}, {"snapshot", "--window-id", "--app", "--timeout-ms", "3000"}, {"snapshot", "--window-id", "w-42", "--timeout-ms", "3000", "--max-depth", "255"}} {
		if started, err := run(context.Background(), nil, nil, nil, args...); started || safeFailure(err) != "probe_command_blocked" {
			t.Fatalf("unexpected result for %q: %v, %v", args, started, err)
		}
	}
	if started, err := run(context.Background(), strings.NewReader("x"), nil, nil, "list-windows"); started || safeFailure(err) != "probe_command_blocked" {
		t.Fatal("diagnostic accepted input")
	}
}

func TestUnknownHelperErrorCodeIsRedacted(t *testing.T) {
	err := helperFailure([]byte(`{"ok":false,"command":"snapshot","error":{"code":"private-material"}}`), "snapshot")
	if got := safeFailure(err); got != "helper_refused" {
		t.Fatalf("unexpected diagnostic %q", got)
	}
}

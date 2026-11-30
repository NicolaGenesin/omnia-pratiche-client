package praticademo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

var errResponseEnvelope = errors.New("invalid helper response")

type diagnosticCode string

func (c diagnosticCode) Error() string { return string(c) }

// Only closed codes leave this layer. In particular, never keep the helper's
// messages: they may include actual window titles, refs, paths or values.
func helperFailure(raw []byte, command string) error {
	var env struct {
		OK      *bool  `json:"ok"`
		Command string `json:"command"`
		Error   struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if len(raw) != 0 && json.Unmarshal(raw, &env) == nil && env.OK != nil && !*env.OK && env.Command == command {
		switch env.Error.Code {
		case "TIMEOUT", "APP_UNRESPONSIVE", "PERM_DENIED", "WINDOW_NOT_FOUND", "AMBIGUOUS_TARGET", "INVALID_ARGS", "POLICY_DENIED", "ACTION_FAILED", "INTERNAL":
			return diagnosticCode(env.Error.Code)
		}
		return diagnosticCode("helper_refused")
	}
	return diagnosticCode("helper_exit")
}

func safeFailure(err error) string {
	var code diagnosticCode
	switch {
	case errors.Is(err, errHelperUnavailable):
		return "helper_unavailable"
	case errors.Is(err, errResponseEnvelope):
		return "response_invalid"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "probe_deadline"
	case errors.As(err, &code):
		return string(code)
	default:
		return "helper_failed"
	}
}

// This runs separately from a worker, without credentials or network. It
// never requests a live value or creates a writable Draft. The second sample
// is diagnostic only; it cannot change the preflight or release any hold.
func diagnose(ctx context.Context, d desktop) string {
	d.command = observationOnly(d.command)
	var all []window
	if _, err := d.command(ctx, nil, &all, nil, "list-windows"); err != nil {
		return "inventory=" + safeFailure(err)
	}
	if all == nil {
		return "inventory=response_invalid"
	}
	windows, phase := candidates(all)
	if phase != "" {
		return "inventory=" + string(phase)
	}
	result := []string{fmt.Sprintf("finestre=%d", len(windows))}
	for i, w := range windows {
		if ctx.Err() != nil {
			result = append(result, "probe_deadline")
			break
		}
		timeout := targetSnapshotMS
		if len(windows) > 1 {
			timeout = quickSnapshotMS
		}
		s, err := d.readSnapshot(ctx, w, timeout, "")
		base := snapshotStatus(s, w, err)
		line := fmt.Sprintf("F%d=%s", i+1, base)
		if needsCompleteRead(base) && ctx.Err() == nil {
			live, p := d.liveCandidates(ctx)
			if p != "" || !sameCandidates(windows, live) || ctx.Err() != nil {
				result = append(result, line, "inventario_non_confermato")
				return strings.Join(result, " | ")
			}
			s, err = d.readSnapshot(ctx, w, fullSnapshotMS, fullWindowDepth)
			line += "/completa=" + snapshotStatus(s, w, err)
		}
		result = append(result, line)
	}
	live, p := d.liveCandidates(ctx)
	if p != "" || !sameCandidates(windows, live) {
		result = append(result, "inventario_non_confermato")
	}
	return strings.Join(result, " | ")
}

func needsCompleteRead(code string) bool {
	switch code {
	case "identity_unproven", "tree_incomplete", "subtree_cut", "TIMEOUT":
		return true
	default:
		return false
	}
}

func observationOnly(run helperCommand) helperCommand {
	return func(ctx context.Context, input io.Reader, out any, permit func() bool, args ...string) (bool, error) {
		list := len(args) == 1 && args[0] == "list-windows"
		snapshot := (len(args) == 5 || len(args) == 7) && args[0] == "snapshot" && args[1] == "--window-id" &&
			hwndID.MatchString(args[2]) && args[3] == "--timeout-ms" &&
			(len(args) == 5 && (args[4] == quickSnapshotMS || args[4] == targetSnapshotMS) ||
				len(args) == 7 && args[4] == fullSnapshotMS && args[5] == "--max-depth" && args[6] == fullWindowDepth)
		if input != nil || permit != nil || !(list || snapshot) {
			return false, diagnosticCode("probe_command_blocked")
		}
		return run(ctx, nil, out, nil, args...)
	}
}

func snapshotStatus(s snap, w window, err error) string {
	if err != nil {
		return safeFailure(err)
	}
	switch {
	case s.Window.ID != w.ID || s.Window.Title != w.Title:
		return "window_mismatch"
	case !snapshotRE.MatchString(s.SnapshotID):
		return "snapshot_ref_invalid"
	case s.IdentityUnproven:
		return "identity_unproven"
	case !s.Complete || s.Truncated:
		return "tree_incomplete"
	case s.Tree.Role == "":
		return "tree_missing"
	case hasState(s.Tree, "hidden", "offscreen"):
		return "root_offscreen"
	}
	_, p, possible := inspectForm(s, w)
	switch p {
	case "":
		return "maschera_standby_vin_visibili"
	case SnapshotFailed:
		return "subtree_cut"
	case WrongForm:
		if possible {
			return "tipo_pratica_non_confermato"
		}
		return "non_maschera"
	default:
		return string(p)
	}
}

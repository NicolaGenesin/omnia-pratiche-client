package praticademo

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
)

const (
	diagnosticReady      = "ready"
	diagnosticIncomplete = "incomplete"
	diagnosticPaused     = "paused"
	maxDiagnosticRows    = 1536
)

// Values are part of the numeric wire contract (diagnostic-wire.md).
const (
	diagnosticWindowComplete = iota
	diagnosticWindowUnavailable
	diagnosticWindowIdentityMissing
	diagnosticSnapshotFailed
	diagnosticSnapshotMismatch
	diagnosticRootMissing
	diagnosticRootOffscreen
	diagnosticHelperIncomplete
	diagnosticHelperUnproven
	diagnosticSubtreeMissing
	diagnosticRowLimit
	diagnosticSnapshotTimeout
)

// Unlike the demo writer, the diagnostic session covers only the confirmed
// Prauto image. Titles, owners, and numeric HWNDs are local checks only.
func diagnosticInventory(ctx context.Context, d desktop) ([]window, bool) {
	list, phase := d.inventory(ctx)
	if phase != "" {
		return nil, false
	}
	type byHandle struct {
		w      window
		handle uint64
	}
	var found []byHandle
	for _, w := range list {
		if !strings.EqualFold(w.App, "Prauto.exe") && !strings.EqualFold(w.App, "Prauto") {
			continue
		}
		if len(found) == maxPraticaWindows || !hwndID.MatchString(w.ID) {
			return nil, false
		}
		handle, err := strconv.ParseUint(w.ID[2:], 10, 64)
		if err != nil {
			return nil, false
		}
		for _, item := range found {
			if item.handle == handle {
				return nil, false
			}
		}
		found = append(found, byHandle{w, handle})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].handle < found[j].handle })
	windows := make([]window, 0, len(found))
	for _, item := range found {
		windows = append(windows, item.w)
	}
	return windows, true
}

func diagnosticAvailable(w window) int {
	if w.PID == 0 || w.Instance == "" {
		return diagnosticWindowIdentityMissing
	}
	if !usableWindow(w) {
		return diagnosticWindowUnavailable
	}
	return diagnosticWindowComplete
}

func sameDiagnosticInventory(a, b []window) bool {
	if len(a) != len(b) {
		return false
	}
	sameBool := func(x, y *bool) bool {
		if x == nil || y == nil {
			return x == nil && y == nil
		}
		return *x == *y
	}
	for i, old := range a {
		w := b[i]
		if old.ID != w.ID || old.PID != w.PID || old.Instance != w.Instance || old.Title != w.Title ||
			!strings.EqualFold(old.App, w.App) || old.Accessible != w.Accessible ||
			!sameBool(old.Visible, w.Visible) || !sameBool(old.Minimized, w.Minimized) {
			return false
		}
	}
	return true
}

func captureDiagnostic(ctx context.Context, d desktop) ([][5]int, string) {
	if ctx.Err() != nil {
		return nil, diagnosticPaused
	}
	d.command = observationOnly(d.command)
	windows, ok := diagnosticInventory(ctx, d)
	if ctx.Err() != nil {
		return nil, diagnosticPaused
	}
	if !ok || len(windows) == 0 {
		return nil, diagnosticIncomplete
	}
	verify := func() bool {
		if ctx.Err() != nil {
			return false
		}
		live, ok := diagnosticInventory(ctx, d)
		return ok && sameDiagnosticInventory(windows, live)
	}
	failure := func() ([][5]int, string) {
		if ctx.Err() != nil {
			return nil, diagnosticPaused
		}
		// No rows survive a lost inventory/owner proof.
		return nil, diagnosticIncomplete
	}

	state := diagnosticReady
	rows := make([][5]int, 0, len(windows))
	remaining := maxDiagnosticRows - len(windows) // reserve window headers
	roots := 0
	for _, w := range windows {
		if diagnosticAvailable(w) == diagnosticWindowComplete {
			roots++
		}
	}
	timeout := targetSnapshotMS
	if len(windows) > 1 {
		timeout = quickSnapshotMS
	}
	for i, w := range windows {
		status := diagnosticAvailable(w)
		var nodes [][5]int
		if status == diagnosticWindowComplete {
			if ctx.Err() != nil {
				return nil, diagnosticPaused
			}
			roots-- // reserve one row for each later readable window's root
			budget := remaining - roots
			s, err := d.readSnapshot(ctx, w, timeout, "")
			if !verify() {
				return failure()
			}
			nodes, status = projectDiagnosticSnapshot(s, err, w, i+1, budget)
			switch status {
			case diagnosticHelperUnproven, diagnosticHelperIncomplete, diagnosticSubtreeMissing, diagnosticSnapshotTimeout:
				// Same window and timeout/depth pair as the v0.2.17 complete retry.
				if ctx.Err() != nil {
					return nil, diagnosticPaused
				}
				full, err := d.readSnapshot(ctx, w, fullSnapshotMS, fullWindowDepth)
				if !verify() {
					return failure()
				}
				retryNodes, retryStatus := projectDiagnosticSnapshot(full, err, w, i+1, budget)
				// A failed retry may leave useful partial data, but a response
				// scoped to a different owner vetoes even the earlier sample.
				if len(retryNodes) != 0 || len(nodes) == 0 || retryStatus == diagnosticSnapshotMismatch {
					nodes, status = retryNodes, retryStatus
				}
			}
		}
		if status != diagnosticWindowComplete {
			state = diagnosticIncomplete
		}
		rows = append(rows, [5]int{i + 1, -2, status, 0, 0})
		rows = append(rows, nodes...)
		remaining -= len(nodes)
	}
	if ctx.Err() != nil {
		return nil, diagnosticPaused
	}
	return rows, state
}

func projectDiagnosticSnapshot(s snap, err error, w window, slot, budget int) ([][5]int, int) {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, diagnosticCode("TIMEOUT")):
		return nil, diagnosticSnapshotTimeout
	case err != nil:
		return nil, diagnosticSnapshotFailed
	case s.Window.ID != w.ID || s.Window.Title != w.Title || !snapshotRE.MatchString(s.SnapshotID):
		return nil, diagnosticSnapshotMismatch
	case s.Tree.Role == "":
		return nil, diagnosticRootMissing
	}
	rows, missing, limited := flattenDiagnosticTree(s.Tree, slot, budget)
	switch {
	case s.IdentityUnproven:
		return rows, diagnosticHelperUnproven
	case !s.Complete || s.Truncated:
		return rows, diagnosticHelperIncomplete
	case hasState(s.Tree, "offscreen", "hidden"):
		return rows, diagnosticRootOffscreen
	case missing:
		return rows, diagnosticSubtreeMissing
	case limited:
		return rows, diagnosticRowLimit
	default:
		return rows, diagnosticWindowComplete
	}
}

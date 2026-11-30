package praticademo

import (
	"context"
	"errors"
	"io"
	"strings"
)

// Phase is the closed dashboard vocabulary; it never includes raw UI output.
type Phase string

const (
	Starting          Phase = "starting"
	WaitingDashboard  Phase = "waiting_dashboard"
	CheckingWindow    Phase = "checking_window"
	InventoryFailed   Phase = "inventory_failed"
	WindowNotFound    Phase = "window_not_found"
	WindowAmbiguous   Phase = "window_ambiguous"
	WindowUnavailable Phase = "window_unavailable"
	SnapshotFailed    Phase = "snapshot_failed"
	WrongForm         Phase = "wrong_form"
	StandbyUnverified Phase = "standby_unverified"
	FieldUnavailable  Phase = "field_unavailable"
	FieldUnreadable   Phase = "field_unreadable"
	FieldNotEmpty     Phase = "field_not_empty"
	ReadyToClaim      Phase = "ready_to_claim"
	ReadyToWrite      Phase = "ready_to_write"
	PreflightTimeout  Phase = "preflight_timeout"
	LocalUnavailable  Phase = "local_unavailable"
	HelperUnavailable Phase = "helper_unavailable"
)

func (p Phase) Valid() bool {
	switch p {
	case Starting, WaitingDashboard, CheckingWindow, InventoryFailed, WindowNotFound,
		WindowAmbiguous, WindowUnavailable, SnapshotFailed, WrongForm, StandbyUnverified,
		FieldUnavailable, FieldUnreadable, FieldNotEmpty, ReadyToClaim, ReadyToWrite, PreflightTimeout,
		LocalUnavailable, HelperUnavailable:
		return true
	default:
		return false
	}
}

// UI operates only on the unique Pratica window selected from a fresh inventory.
type UI interface {
	Select(context.Context) (Draft, Phase)
	Close()
}

type Draft interface {
	CheckEmptyVIN(context.Context) Phase
	// TrySetVIN returns true once the write process has started, even if it
	// later errors out. The supplied guard is called immediately before Start.
	TrySetVIN(context.Context, string, func() bool) bool
	VerifyVIN(context.Context, string) bool
}

var errHelperUnavailable = errors.New("helper_unavailable")

type helperCommand func(context.Context, io.Reader, any, func() bool, ...string) (bool, error)

type desktop struct {
	command helperCommand
	cleanup func()
}

func (d desktop) Close() { d.cleanup() }

func (d desktop) inventory(ctx context.Context) ([]window, Phase) {
	var list []window
	if _, err := d.command(ctx, nil, &list, nil, "list-windows"); err != nil || list == nil {
		if errors.Is(err, errHelperUnavailable) {
			return nil, HelperUnavailable
		}
		return nil, InventoryFailed
	}
	return list, ""
}

func (d desktop) Select(ctx context.Context) (Draft, Phase) {
	list, phase := d.inventory(ctx)
	if phase != "" {
		return nil, phase
	}
	w, reason := target(list)
	switch reason {
	case "":
		return &draft{desktop: d, target: w}, ""
	case praticaMissing:
		return nil, WindowNotFound
	case praticaAmbiguous:
		return nil, WindowAmbiguous
	default:
		return nil, WindowUnavailable
	}
}

type draft struct {
	desktop
	target    window
	ref       string
	snapshot  string
	writeUsed bool
}

func (d *draft) sameTarget(ctx context.Context) bool {
	list, p := d.inventory(ctx)
	w, reason := target(list)
	return p == "" && reason == "" && sameWindow(w, d.target)
}

// Always snapshot the background window by explicit ID, and independently
// prove that the window/process remained the only eligible target around the
// snapshot and live value access. A field without a proven value is not empty.
func (d *draft) readVIN(ctx context.Context) (snap, demoField, string, Phase) {
	var s snap
	if !d.sameTarget(ctx) {
		return s, demoField{}, "", WindowUnavailable
	}
	if _, err := d.command(ctx, nil, &s, nil, "snapshot", "--window-id", d.target.ID, "--timeout-ms", "10000"); err != nil {
		return s, demoField{}, "", SnapshotFailed
	}
	if !d.sameTarget(ctx) {
		return s, demoField{}, "", WindowUnavailable
	}
	f, p := onlyVIN(s, d.target)
	if p != "" {
		return s, f, "", p
	}
	var out struct {
		Ref      string  `json:"ref"`
		Property string  `json:"property"`
		Value    *string `json:"value"`
	}
	if _, err := d.command(ctx, nil, &out, nil, "get", f.ref, "--property", "value"); err != nil || out.Ref != f.ref || out.Property != "value" || out.Value == nil {
		return s, f, "", FieldUnreadable
	}
	if !d.sameTarget(ctx) {
		return s, f, "", WindowUnavailable
	}
	return s, f, *out.Value, ""
}

func (d *draft) CheckEmptyVIN(ctx context.Context) Phase {
	d.ref = ""
	s, f, value, p := d.readVIN(ctx)
	if p != "" {
		return p
	}
	if s.SnapshotID == d.snapshot {
		return SnapshotFailed
	}
	if value != "" {
		return FieldNotEmpty
	}
	d.ref, d.snapshot = f.ref, s.SnapshotID
	return ""
}

func (d *draft) TrySetVIN(ctx context.Context, value string, permit func() bool) bool {
	if d.writeUsed || d.ref == "" || !ValidVIN(value) || permit == nil {
		return false
	}
	d.writeUsed = true
	ref := d.ref
	d.ref = ""
	var out any
	started, _ := d.command(ctx, strings.NewReader(value), &out, permit, "set-value", ref, "--stdin", "--timeout-ms", "3000")
	return started
}

func (d *draft) VerifyVIN(ctx context.Context, value string) bool {
	s, _, actual, p := d.readVIN(ctx)
	return p == "" && s.SnapshotID != d.snapshot && actual == value
}

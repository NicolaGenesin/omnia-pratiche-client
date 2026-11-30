//go:build windows && amd64

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

func TestNativeReleasePicker(t *testing.T) {
	if unsafe.Sizeof(openFileName{}) != 152 || unsafe.Sizeof(wndClass{}) != 80 || unsafe.Sizeof(guiMessage{}) != 48 {
		t.Fatal("unexpected Windows ABI layout")
	}
	dir := t.TempDir()
	store := releaseStore{filepath.Join(dir, "versions")}
	for i, v := range []string{"v0.1.0", "v0.2.0"} {
		p := makeRelease(t, dir, v, map[string][]byte{companionExe: fakePE(byte(i))})
		if _, err := store.install(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.choose("v0.1.0"); err != nil {
		t.Fatal(err)
	}
	ok := false
	configPath := filepath.Join(dir, "companion.json")
	const configJSON = `{"origin":"https://omnia.test","poll_seconds":12.5}`
	if err := os.WriteFile(configPath, []byte(configJSON), 0600); err != nil {
		t.Fatal(err)
	}
	err := runReleaseGUI(store, configPath, func(g *releaseWindow) error {
		if g.probeButton == 0 || g.probeStatus == 0 || g.probeDone != nil {
			return fmt.Errorf("diagnostic control missing or not idle at startup")
		}
		if g.liveButton == 0 || g.liveButton == g.probeButton || g.liveStatus == 0 || g.liveDone != nil || g.liveCancel != nil {
			return fmt.Errorf("live diagnostic control missing or not idle at startup")
		}
		count, _, _ := sendMessage.Call(g.list, 0x18B, 0, 0) // LB_GETCOUNT
		if count != 2 {
			return fmt.Errorf("unexpected native list item count: %d", count)
		}
		// Send the native BN_CLICKED notifications without changing focus on CI.
		sendMessage.Call(g.list, 0x186, 0, 0)
		sendMessage.Call(g.window, 0x111, selectID, g.chooseBtn)
		s, err := store.selection()
		if err != nil {
			return err
		}
		if s.Selected != "v0.2.0" || s.Previous != "v0.1.0" {
			return fmt.Errorf("native selection not applied: %#v", s)
		}
		minPos, _, _ := sendMessage.Call(g.pollSlider, tbmGetRangeMin, 0, 0)
		maxPos, _, _ := sendMessage.Call(g.pollSlider, tbmGetRangeMax, 0, 0)
		pos, _, _ := sendMessage.Call(g.pollSlider, tbmGetPos, 0, 0)
		if minPos != 1 || maxPos != 60 || pos != 25 {
			return fmt.Errorf("native slider range/position: %d–%d, %d", minPos, maxPos, pos)
		}
		sendMessage.Call(g.pollSlider, tbmSetPos, 1, minPos)
		sendMessage.Call(g.window, wmHScroll, tbThumbPosition, g.pollSlider)
		if v, err := loadPollOverride(dir); err != nil || v != 500*time.Millisecond {
			return fmt.Errorf("native slider min not saved: %s, %v", v, err)
		}
		sendMessage.Call(g.pollSlider, tbmSetPos, 1, maxPos)
		sendMessage.Call(g.window, wmHScroll, tbThumbTrack, g.pollSlider)
		if v, err := loadPollOverride(dir); err != nil || v != 500*time.Millisecond {
			return fmt.Errorf("native drag did not debounce: %s, %v", v, err)
		}
		sendMessage.Call(g.window, wmTimer, pollTimerID, 0)
		if v, err := loadPollOverride(dir); err != nil || v != 30*time.Second {
			return fmt.Errorf("native slider max not saved: %s, %v", v, err)
		}
		sendMessage.Call(g.window, 0x111, rollbackID, g.rollbackBtn)
		s, err = store.selection()
		if err != nil {
			return err
		}
		if s.Selected != "v0.1.0" {
			return fmt.Errorf("native rollback not applied: %#v", s)
		}
		// Drive Stop via the actual native command, with no UIA or network.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		g.liveDone, g.liveCancel = make(chan diagnosticResult, 1), cancel
		g.liveDone <- diagnosticResult{end: diagnosticStopped}
		sendMessage.Call(g.window, 0x111, liveDiagnosticID, g.liveButton)
		stopEnabled, _, _ := isWindowEnabled.Call(g.liveButton)
		stoppedBeforeTimer := ctx.Err() != nil
		sendMessage.Call(g.window, wmTimer, liveDiagnosticTimerID, 0)
		startEnabled, _, _ := isWindowEnabled.Call(g.liveButton)
		if !stoppedBeforeTimer || stopEnabled != 0 || startEnabled == 0 || g.liveDone != nil {
			return fmt.Errorf("native live diagnostic Stop did not cancel and reset")
		}
		ok = true
		return nil
	})
	if err != nil || !ok {
		t.Fatalf("native picker: %v", err)
	}
	if data, err := os.ReadFile(configPath); err != nil || string(data) != configJSON {
		t.Fatalf("station config unexpectedly changed: %v", err)
	}
	if err := runReleaseGUI(store, configPath, func(g *releaseWindow) error {
		pos, _, _ := sendMessage.Call(g.pollSlider, tbmGetPos, 0, 0)
		if pos != 60 {
			return fmt.Errorf("native slider did not restore its saved value: %d", pos)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStationDiagnosticRequiresLocalConsentPrerequisites(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "companion.json")
	ctx := context.Background()
	if result := runStationDiagnostic(ctx, configPath, nil); result.end != diagnosticConfig {
		t.Fatalf("missing config should stop locally: %+v", result)
	}
	for _, item := range []struct {
		mode string
		end  diagnosticEnd
	}{{"monitor", diagnosticConfig}, {"pratica_demo", diagnosticToken}} {
		configJSON := fmt.Sprintf(`{"origin":"https://127.0.0.1:1","mode":%q}`, item.mode)
		if err := os.WriteFile(configPath, []byte(configJSON), 0600); err != nil {
			t.Fatal(err)
		}
		if result := runStationDiagnostic(ctx, configPath, nil); result.end != item.end {
			t.Fatalf("unexpected prerequisite result for %q: %+v", item.mode, result)
		}
	}
	tokenPath := filepath.Join(dir, "station.token")
	if err := os.WriteFile(tokenPath, []byte("not-a-token"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := runStationDiagnostic(ctx, configPath, nil); result.end != diagnosticToken {
		t.Fatalf("invalid token should stop locally: %+v", result)
	}
	if err := os.WriteFile(tokenPath, []byte(diagnosticFixtureToken), 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := lockInstance(dir) // same lock acquired by the bare worker
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if result := runStationDiagnostic(ctx, configPath, nil); result.end != diagnosticBusy {
		t.Fatalf("station lock must gate all diagnostics: %+v", result)
	}
}

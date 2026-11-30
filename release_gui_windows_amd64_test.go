//go:build windows && amd64

package main

import (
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

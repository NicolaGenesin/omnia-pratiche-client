//go:build windows && amd64

package main

import (
	"fmt"
	"path/filepath"
	"testing"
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
	err := runReleaseGUI(store, func(g *releaseWindow) error {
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
}

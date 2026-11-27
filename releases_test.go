package main

import (
	"archive/zip"
	"bytes"

	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func fakePE(extra byte) []byte {
	b := make([]byte, 256)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[60:], 128)
	copy(b[128:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(b[132:], 0x8664)
	binary.LittleEndian.PutUint16(b[150:], 0x0002)
	binary.LittleEndian.PutUint16(b[152:], 0x020b)
	b[len(b)-1] = extra
	return b
}

func makeRelease(t *testing.T, dir, version string, entries map[string][]byte) string {
	t.Helper()
	name := "omnia-step2-" + version + "-windows-amd64.zip"
	path := filepath.Join(dir, name)
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for name, b := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReleaseDoesNotRequireOrReadChecksumSidecar(t *testing.T) {
	dir := t.TempDir()
	store := releaseStore{filepath.Join(dir, "releases")}
	for i, version := range []string{"v0.2.1", "v0.2.2"} {
		archive := makeRelease(t, dir, version, map[string][]byte{companionExe: fakePE(byte(i))})
		if i == 1 {
			if err := os.WriteFile(archive+".sha256", []byte("invalid optional checksum"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := store.install(archive); err != nil || got != version {
			t.Fatalf("ZIP-only import: got %q, %v", got, err)
		}
		if _, err := store.verifiedBinary(version); err != nil {
			t.Fatalf("installed binary: %v", err)
		}
	}
}

func TestReleaseSelection(t *testing.T) {
	dir := t.TempDir()
	store := releaseStore{filepath.Join(dir, "releases")}
	if _, err := store.launchCandidate(); err == nil {
		t.Fatal("launched without an explicit selection")
	}
	older := makeRelease(t, dir, "v0.2.0", map[string][]byte{companionExe: fakePE(1)})
	newer := makeRelease(t, dir, "v0.10.0", map[string][]byte{companionExe: fakePE(2)})
	for _, p := range []string{older, newer} {
		if _, err := store.install(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.install(older); err == nil || err.Error() != "release_already_installed" {
		t.Fatalf("duplicate: %v", err)
	}
	if list, err := store.versions(); err != nil || !reflect.DeepEqual(list, []string{"v0.10.0", "v0.2.0"}) {
		t.Fatalf("versions: %v %v", list, err)
	}
	if selection, err := store.selection(); err != nil || selection.Selected != "" {
		t.Fatal("installation must not activate a release")
	}
	// The version store remains editable as a next-start preference while the
	// worker holds its independent lock. It does not signal or stop the worker.
	worker, err := lockInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	for _, v := range []string{"v0.2.0", "v0.10.0", "v0.10.0"} {
		if err := store.choose(v); err != nil {
			t.Fatal(err)
		}
	}
	if sel, err := store.selection(); err != nil || sel != (releaseSelection{"v0.10.0", "v0.2.0"}) {
		t.Fatalf("selection: %v %v", sel, err)
	}
	path, err := store.launchCandidate()
	if err != nil || filepath.Base(filepath.Dir(path)) != "v0.10.0" {
		t.Fatalf("candidate: %v %v", path, err)
	}
	if err := os.WriteFile(path, fakePE(7), 0600); err != nil {
		t.Fatal(err)
	}
	path, err = store.launchCandidate()
	if err != nil || filepath.Base(filepath.Dir(path)) != "v0.2.0" {
		t.Fatalf("fallback: %v %v", path, err)
	}
	if err := store.rollback(); err != nil {
		t.Fatal(err)
	}
	if sel, err := store.selection(); err != nil || sel.Selected != "v0.2.0" {
		t.Fatalf("rollback: %v %v", sel, err)
	}
	if err := store.rollback(); err == nil {
		t.Fatal("roll back must reject corrupt previous version")
	}
	if err := store.choose("../companion.json"); err == nil {
		t.Fatal("traversal accepted")
	}
	if _, err := store.verifiedBinary("v0.10.0"); err == nil {
		t.Fatal("corrupt binary accepted")
	}
}

func TestReleaseInvalidPackages(t *testing.T) {
	dir := t.TempDir()
	store := releaseStore{filepath.Join(dir, "releases")}
	archive := filepath.Join(dir, "omnia-step2-v0.3.0-windows-amd64.zip")
	if err := os.WriteFile(archive, []byte("not a ZIP"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.install(archive); err == nil || err.Error() != errUnsafeZip {
		t.Fatalf("bad archive: %v", err)
	}
	for i, item := range []struct {
		entries map[string][]byte
		want    string
	}{
		{map[string][]byte{"../omnia-step2.exe": fakePE(2)}, errUnsafeZip},
		{map[string][]byte{companionExe: fakePE(2), "cmd.exe": fakePE(3)}, errUnsafeZip},
		{map[string][]byte{companionExe: []byte("not an exe")}, errPE},
	} {
		p := makeRelease(t, dir, fmt.Sprintf("v0.4.%d", i), item.entries)
		if _, err := store.install(p); err == nil || err.Error() != item.want {
			t.Fatalf("invalid ZIP: %v", err)
		}
	}
	if list, err := store.versions(); err != nil || len(list) != 0 {
		t.Fatalf("partial packages: %v %v", list, err)
	}
}

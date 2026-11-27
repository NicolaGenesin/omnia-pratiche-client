//go:build !windows || !amd64

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func showReleaseGUI(releaseStore, string) error { return errors.New("windows_gui_required") }

// Only Windows amd64 is supported. Other platforms never become ready;
// this shim supports host-side protocol tests, not another runtime target.
func sessionReason() string           { return "session_unavailable" }
func configureAgentProcess(*exec.Cmd) {}
func localPath(path string) bool      { return filepath.IsAbs(path) }
func lockInstance(dir string) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, "companion.lock"), os.O_CREATE|os.O_RDWR, 0600)
}

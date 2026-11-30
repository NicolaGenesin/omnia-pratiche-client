//go:build windows && amd64

package praticademo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"syscall"
	"time"
)

// Set at link time from the tested Windows build. An unpinned build refuses it.
var expectedHelper string

func helper(home string) (string, error) {
	if len(embeddedHelper) == 0 || len(embeddedHelper) > 16<<20 {
		return "", errors.New("embedded UIA helper missing")
	}
	sum := sha256.Sum256(embeddedHelper)
	if hex.EncodeToString(sum[:]) != expectedHelper {
		return "", errors.New("embedded UIA helper digest mismatch")
	}
	// This directory is a new, private run directory, not the current working
	// directory. Do not accept or replace a user-supplied executable.
	path := filepath.Join(home, "agent-desktop.exe")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		return "", err
	}
	_, writeErr := f.Write(embeddedHelper)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return "", err
	}
	return path, nil
}

type bounded struct {
	buf   bytes.Buffer
	limit int
}

func (b *bounded) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		return 0, errors.New("output limit")
	}
	return b.buf.Write(p)
}

// OpenUI prepares the checked embedded helper. No desktop action is taken
// until the listener has received a confirmed candidate from the dashboard.
func OpenUI() (UI, error) {
	d, err := openDesktop()
	if err != nil {
		return nil, err
	}
	return d, nil
}

// Diagnose opens a separate private helper instance. It cannot reach the
// worker/queue; its only commands are inventory and scoped UIA reads.
func Diagnose(ctx context.Context) string {
	d, err := openDesktop()
	if err != nil {
		return "probe=helper_unavailable"
	}
	defer d.Close()
	return diagnose(ctx, d)
}

func openDesktop() (desktop, error) {
	if _, err := License(); err != nil {
		return desktop{}, errHelperUnavailable
	}
	home, err := os.MkdirTemp("", "omnia-pratica-uia-")
	if err != nil {
		return desktop{}, errHelperUnavailable
	}
	cleanup := func() { _ = os.RemoveAll(home) }
	path, err := helper(home)
	if err != nil {
		cleanup()
		return desktop{}, errHelperUnavailable
	}
	command := func(ctx context.Context, input io.Reader, into any, ready func() bool, args ...string) (bool, error) {
		return observeInput(ctx, path, home, input, into, ready, args...)
	}
	return desktop{command: command, cleanup: cleanup}, nil
}

func observeInput(parent context.Context, path, stateHome string, input io.Reader, into any, ready func() bool, args ...string) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.Stdin = input
	// Do not inherit arbitrary credentials or flags that could change the
	// helper's behavior. Its only state directory is this private run folder.
	for _, key := range []string{"SystemRoot", "WINDIR", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	cmd.Env = append(cmd.Env, "AGENT_DESKTOP_HOME="+stateHome)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output := &bounded{limit: 12 << 20}
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	// This is the last local check. If not authorized, do not even start the
	// helper; on a failed Start there was no invocation to read back.
	if (ready != nil && !ready()) || ctx.Err() != nil {
		return false, errors.New("local_guard_blocked")
	}
	if err := cmd.Start(); err != nil {
		return false, errHelperUnavailable
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if uint32(exit.ExitCode()) == 0xC0000135 {
				return true, errHelperUnavailable
			}
			return true, helperFailure(output.buf.Bytes(), args[0])
		}
		return true, err
	}
	return true, decodeResponse(output.buf.Bytes(), args[0], into)
}

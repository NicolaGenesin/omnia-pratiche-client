//go:build windows

package main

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

	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Set at link time from the tested Windows build. An unpinned build refuses it.
var expectedHelper string

var user32 = syscall.NewLazyDLL("user32.dll")
var dialog = user32.NewProc("MessageBoxW")

func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func message(text string, flags uintptr) uintptr {
	r, _, _ := dialog.Call(0, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("Omnia — Verifica Standby"))), flags)
	return r
}

func helper() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(exe), "agent-desktop.exe")
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	if n, err := io.Copy(hash, io.LimitReader(f, (16<<20)+1)); err != nil || n > 16<<20 || hex.EncodeToString(hash.Sum(nil)) != expectedHelper {
		return "", errors.New("helper non verificato")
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

func observe(path, stateHome string, into any, args ...string) error {
	return observeInput(path, stateHome, nil, into, args...)
}

func observeInput(path, stateHome string, input io.Reader, into any, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.Stdin = input
	for _, v := range os.Environ() {
		k, _, _ := strings.Cut(v, "=")
		if !strings.HasPrefix(strings.ToUpper(k), "AGENT_DESKTOP_") && !strings.EqualFold(k, "RUST_LOG") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "AGENT_DESKTOP_HOME="+stateHome)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output := &bounded{limit: 12 << 20}
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return err
	}
	return decodeResponse(output.buf.Bytes(), args[0], into)
}

func browse(path, stateHome string) ([]window, error) {
	var list []window
	if err := observe(path, stateHome, &list, "list-windows"); err != nil {
		return nil, err
	}
	if list == nil {
		return nil, errors.New("missing window inventory")
	}
	return list, nil
}

const windowChanged = "Standby NON verificato (F06): non posso confermare l’identità della finestra letta. Lascia aperta la maschera e riprova."

func currentTarget(path, home string, expected window) error {
	list, err := browse(path, home)
	if err != nil {
		return err
	}
	w, reason := target(list)
	if reason != "" || !sameWindow(w, expected) {
		return errors.New("target changed")
	}
	return nil
}

func verify() string {
	path, err := helper()
	if err != nil {
		return "Standby NON verificato: agent-desktop.exe manca o non è quello fornito. Estrai tutto lo ZIP nella stessa cartella."
	}
	stateHome, err := os.MkdirTemp("", "omnia-standby-")
	if err != nil {
		return "Standby NON verificato: cartella temporanea non disponibile."
	}
	defer os.RemoveAll(stateHome)
	if message("Controllo in sola lettura: nessun clic nel gestionale, nessuna compilazione o salvataggio.\n\nLascia aperta una sola finestra di Buffetti Pratica, anche dietro le altre finestre ma non ridotta a icona.", 0x41) != 1 {
		return ""
	}
	list, err := browse(path, stateHome)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && uint32(exit.ExitCode()) == 0xC0000135 {
			return "Standby NON verificato (F07): manca una libreria richiesta da agent-desktop. Chiedi all’amministratore di verificare il runtime Microsoft Visual C++ x64."
		}
		return "Standby NON verificato (F01): agent-desktop non ha restituito l’elenco delle finestre. Usa la stessa sessione Windows di Buffetti e controlla che il sistema non blocchi il componente incluso."
	}
	initial, reason := target(list)
	if reason != "" {
		return "Standby NON verificato (F02): " + reason + ". Non procedere con la compilazione."
	}
	var out snap
	if observe(path, stateHome, &out, "snapshot", "--window-id", initial.ID, "--timeout-ms", "10000") != nil {
		return "Standby NON verificato (F05): lettura UI Automation fallita. Controlla che il gestionale e il verificatore siano nella stessa sessione Windows."
	}
	if currentTarget(path, stateHome, initial) != nil || out.IdentityUnproven || out.Window.ID != initial.ID || out.Window.Title != initial.Title {
		return windowChanged
	}
	return status(out.Complete && !out.Truncated, out.Tree)
}
func main() {
	if runMode == "demo-fill" {
		if text := runDemo(); text != "" {
			message(text, 0x40)
		}
		return
	}
	if text := verify(); text != "" {
		message(text, 0x40)
	}
}

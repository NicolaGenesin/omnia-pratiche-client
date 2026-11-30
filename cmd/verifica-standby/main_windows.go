//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const expectedHelper = "a7ef5e539fb97287a35eb9ed49d3803b4d6bd705bc4106eb28617229f9be679e"

var hwndID = regexp.MustCompile(`^w-[1-9][0-9]{0,19}$`)
var user32 = syscall.NewLazyDLL("user32.dll")
var dialog = user32.NewProc("MessageBoxW")
var getForegroundWindow = user32.NewProc("GetForegroundWindow")

func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func message(text string, flags uintptr) uintptr {
	r, _, _ := dialog.Call(0, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("Omnia — Verifica Standby"))), 0x00040000|flags)
	return r
}

type window struct {
	ID         string `json:"id"`
	PID        uint32 `json:"pid"`
	Instance   string `json:"process_instance"`
	Focused    bool   `json:"is_focused"`
	Accessible bool   `json:"accessible"`
	Title      string `json:"title"`
	App        string `json:"app_name"`
}
type inventory struct {
	Windows []window `json:"windows"`
}
type snap struct {
	Complete  bool   `json:"complete"`
	Truncated bool   `json:"truncated"`
	Tree      node   `json:"tree"`
	Window    window `json:"window"`
}

var stateHome string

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
	if _, err = io.Copy(hash, io.LimitReader(f, 16<<20)); err != nil || hex.EncodeToString(hash.Sum(nil)) != expectedHelper {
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

func observe(path string, into any, args ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.Dir(path)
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
	var env struct {
		Ok      bool            `json:"ok"`
		Command string          `json:"command"`
		Data    json.RawMessage `json:"data"`
	}
	return cmd.Run() == nil && json.Unmarshal(output.buf.Bytes(), &env) == nil && env.Ok && env.Command == args[0] && json.Unmarshal(env.Data, into) == nil
}

func browse(path string) []window {
	var list inventory
	if !observe(path, &list, "list-windows") {
		return nil
	}
	return list.Windows
}
func candidate(w window) bool {
	// Require a recognizable Pratica or immatricolazione title or application name.
	for _, label := range []string{w.Title, w.App} {
		n := strings.ToLower(label)
		if strings.Contains(n, "buffetti") || strings.Contains(n, "dylog") || strings.Contains(n, "pratica") || strings.Contains(n, "immatricolazion") {
			return true
		}
	}
	return false
}
func target(list []window) (window, bool) {
	var found window
	for _, w := range list {
		if w.Focused && candidate(w) && w.Accessible && w.PID != 0 && hwndID.MatchString(w.ID) {
			if found.ID != "" {
				return window{}, false
			}
			found = w
		}
	}
	return found, found.ID != ""
}

// Wait for the operator to bring the expected application forward. Never
// switch focus ourselves or require the operator to hit a fixed countdown.
func waitForTarget(path string) (window, bool) {
	deadline := time.Now().Add(20 * time.Second)
	last := uintptr(0)
	var lastListing time.Time
	for time.Now().Before(deadline) {
		hwnd, _, _ := getForegroundWindow.Call()
		if hwnd != 0 && (hwnd != last || time.Since(lastListing) > 2*time.Second) {
			last, lastListing = hwnd, time.Now()
			if w, ok := target(browse(path)); ok {
				return w, true
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return window{}, false
}

func verify() string {
	path, err := helper()
	if err != nil {
		return "Standby NON verificato: agent-desktop.exe manca o non è quello fornito. Estrai tutto lo ZIP nella stessa cartella."
	}
	stateHome, err = os.MkdirTemp("", "omnia-standby-")
	if err != nil {
		return "Standby NON verificato: cartella temporanea non disponibile."
	}
	defer os.RemoveAll(stateHome)
	if message("Controllo in sola lettura: nessun clic nel gestionale, nessuna compilazione o salvataggio.\n\nDopo OK, porta davanti Buffetti Pratica (puoi usare Alt+Tab) e lascia aperta la maschera.", 0x41) != 1 {
		return ""
	}
	initial, ok := waitForTarget(path)
	if !ok {
		return "Standby NON verificato: non ho identificato Buffetti Pratica come finestra in primo piano. Riprova portando davanti il gestionale. Se il problema persiste, segnala questo messaggio."
	}
	var out snap
	if !observe(path, &out, "snapshot", "--window-id", initial.ID, "--timeout-ms", "10000") {
		return "Standby NON verificato: lettura della finestra fallita. Controlla che il gestionale e lo strumento siano aperti come lo stesso utente e segnala il messaggio."
	}
	current, ok := target(browse(path))
	if !ok || (initial.ID != current.ID || initial.PID != current.PID || initial.Instance != current.Instance || initial.Title != current.Title) {
		return "Standby NON verificato: la finestra è cambiata durante la lettura."
	}
	if out.Window.ID != initial.ID || out.Window.Title != initial.Title {
		return "Standby NON verificato: non posso confermare quale finestra è stata letta."
	}
	return status(out.Complete && !out.Truncated, out.Tree)
}
func main() {
	if text := verify(); text != "" {
		message(text, 0x40)
	}
}

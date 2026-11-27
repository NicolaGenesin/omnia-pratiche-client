//go:build windows && amd64

package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	createWindow     = user32.NewProc("CreateWindowExW")
	registerClass    = user32.NewProc("RegisterClassExW")
	unregisterClass  = user32.NewProc("UnregisterClassW")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	getMessage       = user32.NewProc("GetMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	isDialogMessage  = user32.NewProc("IsDialogMessageW")
	postQuitMessage  = user32.NewProc("PostQuitMessage")
	showWindow       = user32.NewProc("ShowWindow")
	destroyWindow    = user32.NewProc("DestroyWindow")
	loadCursor       = user32.NewProc("LoadCursorW")
	setWindowText    = user32.NewProc("SetWindowTextW")
	sendMessage      = user32.NewProc("SendMessageW")
	messageBox       = user32.NewProc("MessageBoxW")
	enableWindow     = user32.NewProc("EnableWindow")
	getModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	getStockObject   = syscall.NewLazyDLL("gdi32.dll").NewProc("GetStockObject")
	comdlg32         = syscall.NewLazyDLL("comdlg32.dll")
	getOpenFileName  = comdlg32.NewProc("GetOpenFileNameW")
	commDlgError     = comdlg32.NewProc("CommDlgExtendedError")
)

type wndClass struct {
	Size, Style                   uint32
	Proc                          uintptr
	ClassExtra, WindowExtra       int32
	Instance, Icon, Cursor, Brush uintptr
	Menu, ClassName               *uint16
	SmallIcon                     uintptr
}
type guiMessage struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

// OPENFILENAMEW: pointer fields retain their native 64-bit alignment.
type openFileName struct {
	Size                         uint32
	Owner, Instance              uintptr
	Filter, CustomFilter         *uint16
	MaxCustomFilter, FilterIndex uint32
	File                         *uint16
	MaxFile                      uint32
	FileTitle                    *uint16
	MaxFileTitle                 uint32
	InitialDir, Title            *uint16
	Flags                        uint32
	FileOffset, FileExtension    uint16
	DefaultExt                   *uint16
	CustomData, Hook             uintptr
	Template                     *uint16
	PVReserved                   uintptr
	DWReserved, FlagsEx          uint32
}

func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

const (
	labelID        = 90
	listID         = 91
	importID       = 101
	selectID       = 102
	rollbackID     = 103
	wsChildVisible = 0x50000000
	wsTabstop      = 0x00010000
)

type releaseWindow struct {
	store                                       releaseStore
	window, title, list, chooseBtn, rollbackBtn uintptr
	versions                                    []string
}

func (g *releaseWindow) prompt(text string, flags uintptr) uintptr {
	value, _, _ := messageBox.Call(g.window, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("Omnia · Versioni del companion"))), flags)
	return value
}
func (g *releaseWindow) failure(err error) {
	label := map[string]string{
		errPackageName:              "Il nome del pacchetto non corrisponde a una release Windows x64 di Omnia.",
		errPackageHash:              "Checksum non valido. Tieni lo ZIP ufficiale e il suo .sha256 nella stessa cartella.",
		errUnsafeZip:                "Struttura del pacchetto non valida.",
		errPE:                       "Il pacchetto non contiene un eseguibile Windows x64 valido.",
		errNotFound:                 "La versione non è disponibile o il file non supera la verifica.",
		"no_previous_release":       "Nessuna versione precedente salvata.",
		"release_already_installed": "La versione è già installata. Le release esistenti non vengono sovrascritte.",
		"selection_invalid":         "Lo stato della selezione non è leggibile.",
		"instance_lock_unavailable": "Il gestore versioni è occupato. Riprova tra poco.",
	}[err.Error()]
	if label == "" {
		label = "Operazione non completata. Nessuna versione in esecuzione è stata interrotta."
	}
	g.prompt(label, 0x10)
}

func (g *releaseWindow) reload() error {
	versions, err := g.store.versions()
	if err != nil {
		return err
	}
	sel, err := g.store.selection()
	if err != nil {
		return err
	}
	g.versions = versions
	sendMessage.Call(g.list, 0x184, 0, 0) // LB_RESETCONTENT
	active := uintptr(0)
	for i, v := range versions {
		sendMessage.Call(g.list, 0x180, 0, uintptr(unsafe.Pointer(wide(v))))
		if v == sel.Selected {
			active = uintptr(i)
		}
	}
	if len(versions) > 0 {
		sendMessage.Call(g.list, 0x186, active, 0)
	} // LB_SETCURSEL
	next, previous := sel.Selected, sel.Previous
	if next == "" {
		next = "nessuna"
	}
	if previous == "" {
		previous = "nessuna"
	}
	setWindowText.Call(g.title, uintptr(unsafe.Pointer(wide("Al prossimo avvio: "+next+"     Precedente: "+previous))))
	enableWindow.Call(g.chooseBtn, uintPtrBool(len(versions) > 0))
	enableWindow.Call(g.rollbackBtn, uintPtrBool(sel.Previous != ""))
	return nil
}
func uintPtrBool(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func (g *releaseWindow) pickZIP() (string, error) {
	var file [32768]uint16
	filter := append(append(syscall.StringToUTF16("Release Omnia (*.zip)"), syscall.StringToUTF16("*.zip")...), 0)
	args := openFileName{Owner: g.window, Filter: &filter[0], FilterIndex: 1, File: &file[0], MaxFile: uint32(len(file)), Title: wide("Seleziona lo ZIP della release Omnia"), Flags: 0x00080000 | 0x1000 | 0x0800 | 0x08}
	args.Size = uint32(unsafe.Sizeof(args))
	ok, _, _ := getOpenFileName.Call(uintptr(unsafe.Pointer(&args)))
	runtime.KeepAlive(filter)
	if ok != 0 {
		return syscall.UTF16ToString(file[:]), nil
	}
	if code, _, _ := commDlgError.Call(); code != 0 {
		return "", errors.New("file_dialog_failed")
	}
	return "", nil
}

func (g *releaseWindow) action(id uint16) {
	var err error
	switch id {
	case importID:
		var archive string
		archive, err = g.pickZIP()
		if err == nil && archive == "" {
			return
		}
		if err == nil && g.prompt("Importa solo ZIP e checksum ottenuti dalla release ufficiale di Omnia. Importare questo pacchetto?", 0x24|0x100) != 6 {
			return
		}
		if err == nil {
			_, err = g.store.install(archive)
		}
	case selectID:
		index, _, _ := sendMessage.Call(g.list, 0x188, 0, 0) // LB_GETCURSEL
		if index >= uintptr(len(g.versions)) {
			return
		}
		err = g.store.choose(g.versions[index])
	case rollbackID:
		err = g.store.rollback()
	default:
		return
	}
	if err == nil {
		err = g.reload()
	}
	if err != nil {
		g.failure(err)
	}
}

func showReleaseGUI(store releaseStore) error {
	return runReleaseGUI(store, nil)
}

// The hook exercises native controls in a disposable Windows test process,
// without waiting in the visible event loop or touching a workstation.
func runReleaseGUI(store releaseStore, onReady func(*releaseWindow) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := releaseWindow{store: store}
	class := wide("OmniaReleasePickerWindow")
	hInstance, _, _ := getModuleHandle.Call(0)
	cursor, _, _ := loadCursor.Call(0, 32512) // IDC_ARROW
	cb := syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		switch msg {
		case 0x111: // WM_COMMAND
			if g.list != 0 && wParam>>16 == 0 {
				g.action(uint16(wParam))
			}
			return 0
		case 0x0002:
			if onReady == nil {
				postQuitMessage.Call(0)
			}
			return 0
		default:
			r, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
			return r
		}
	})
	wc := wndClass{Proc: cb, Instance: hInstance, Cursor: cursor, Brush: 6, ClassName: class}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, _ := registerClass.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return errors.New("gui_register_failed")
	}
	defer unregisterClass.Call(uintptr(unsafe.Pointer(class)), hInstance)
	const defaultPosition = 0x80000000
	hwnd, _, _ := createWindow.Call(0x10000, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(wide("Omnia · Versioni del companion"))), 0x00CA0000, defaultPosition, defaultPosition, 600, 340, 0, 0, hInstance, 0)
	if hwnd == 0 {
		return errors.New("gui_window_failed")
	}
	g.window = hwnd
	defer destroyWindow.Call(hwnd)
	font, _, _ := getStockObject.Call(17) // DEFAULT_GUI_FONT
	control := func(class, text string, flags, x, y, w, h, id uintptr) uintptr {
		handle, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))), wsChildVisible|flags, x, y, w, h, hwnd, id, hInstance, 0)
		if handle != 0 && font != 0 {
			sendMessage.Call(handle, 0x30, font, 1)
		}
		return handle
	}
	g.title = control("STATIC", "", 0, 18, 16, 548, 25, labelID)
	g.list = control("LISTBOX", "", wsTabstop|0x000001|0x200000|0x800000, 18, 48, 548, 166, listID) // LBS_NOTIFY, WS_VSCROLL, WS_BORDER
	importButton := control("BUTTON", "Importa ZIP…", wsTabstop, 18, 225, 154, 32, importID)
	g.chooseBtn = control("BUTTON", "Usa al prossimo avvio", wsTabstop, 183, 225, 194, 32, selectID)
	g.rollbackBtn = control("BUTTON", "Torna alla precedente", wsTabstop, 388, 225, 178, 32, rollbackID)
	note := control("STATIC", "La scelta non interrompe il companion già in esecuzione.", 0, 18, 270, 548, 22, 0)
	if g.title == 0 || g.list == 0 || importButton == 0 || g.chooseBtn == 0 || g.rollbackBtn == 0 || note == 0 {
		return errors.New("gui_controls_failed")
	}
	if err := g.reload(); err != nil {
		if onReady == nil {
			g.failure(err)
		}
		return err
	}
	if onReady != nil {
		return onReady(&g)
	}
	showWindow.Call(hwnd, 5)
	var message guiMessage
	for {
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(r) {
		case 0:
			return nil
		case -1:
			return errors.New("gui_message_failed")
		}
		if handled, _, _ := isDialogMessage.Call(hwnd, uintptr(unsafe.Pointer(&message))); handled == 0 {
			translateMessage.Call(uintptr(unsafe.Pointer(&message)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
}

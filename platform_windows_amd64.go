//go:build windows && amd64

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	wtsapi32                = syscall.NewLazyDLL("wtsapi32.dll")
	user32                  = syscall.NewLazyDLL("user32.dll")
	processIDToSessionID    = kernel32.NewProc("ProcessIdToSessionId")
	lockFileEx              = kernel32.NewProc("LockFileEx")
	getDriveType            = kernel32.NewProc("GetDriveTypeW")
	wtsQuery                = wtsapi32.NewProc("WTSQuerySessionInformationW")
	wtsFree                 = wtsapi32.NewProc("WTSFreeMemory")
	getProcessWindowStation = user32.NewProc("GetProcessWindowStation")
	getUserObjectInfo       = user32.NewProc("GetUserObjectInformationW")
	openInputDesktop        = user32.NewProc("OpenInputDesktop")
	closeDesktop            = user32.NewProc("CloseDesktop")
)

// WTSINFOEXW (amd64): DWORD Level then an 8-byte-aligned union;
// WTSINFOEX_LEVEL1_W starts with SessionId, SessionState, SessionFlags.
type wtsInfoExPrefix struct {
	Level, _         uint32
	ID, State, Flags uint32
}

func sessionReason() string {
	const (
		wtsSessionInfoEx      = 25
		wtsActive             = 0
		wtsSessionStateLock   = 0
		wtsSessionStateUnlock = 1
		desktopReadObjects    = 0x0001
	)
	var session uint32
	ok, _, _ := processIDToSessionID.Call(uintptr(os.Getpid()), uintptr(unsafe.Pointer(&session)))
	if ok == 0 || session == 0 {
		return "session_unavailable"
	}
	station, _, _ := getProcessWindowStation.Call()
	if !strings.EqualFold(userObjectName(station), "WinSta0") {
		return "session_unavailable"
	}
	var data unsafe.Pointer
	var size uint32
	ok, _, _ = wtsQuery.Call(0, uintptr(session), wtsSessionInfoEx, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || data == nil {
		return "session_unavailable"
	}
	defer wtsFree.Call(uintptr(data))
	if size < uint32(unsafe.Sizeof(wtsInfoExPrefix{})) {
		return "session_unavailable"
	}
	info := (*wtsInfoExPrefix)(data)
	if info.Level != 1 || info.ID != session || info.State != wtsActive {
		return "session_unavailable"
	}
	if info.Flags == wtsSessionStateLock {
		return "session_locked"
	}
	if info.Flags != wtsSessionStateUnlock {
		return "session_unavailable"
	}
	// OpenInputDesktop refuses disconnected/noninteractive/secure desktops;
	// also reject a desktop other than the normal Default input desktop.
	desktop, _, _ := openInputDesktop.Call(0, 0, desktopReadObjects)
	if desktop == 0 {
		return "session_unavailable"
	}
	defer closeDesktop.Call(desktop)
	if !strings.EqualFold(userObjectName(desktop), "Default") {
		return "session_unavailable"
	}
	return "none"
}

func userObjectName(handle uintptr) string {
	if handle == 0 {
		return ""
	}
	const uoiName = 2
	var name [128]uint16
	var needed uint32
	ok, _, _ := getUserObjectInfo.Call(handle, uoiName, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&needed)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(name[:])
}

func lockInstance(dir string) (*os.File, error) {
	const exclusiveNonBlocking = 0x0002 | 0x0001
	f, err := os.OpenFile(filepath.Join(dir, "companion.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, errors.New("instance_lock_unavailable")
	}
	var offset syscall.Overlapped
	ok, _, _ := lockFileEx.Call(f.Fd(), exclusiveNonBlocking, 0, 1, 0, uintptr(unsafe.Pointer(&offset)))
	if ok == 0 {
		f.Close()
		return nil, errors.New("instance_lock_unavailable")
	}
	// Closing the handle (including process exit) releases the lock.
	return f, nil
}

func configureAgentProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

func localPath(path string) bool {
	volume := filepath.VolumeName(path)
	if !filepath.IsAbs(path) || len(volume) != 2 || volume[1] != ':' {
		return false // reject UNC and device paths, not just relative paths
	}
	root, err := syscall.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return false
	}
	kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(root)))
	return kind == 3 // DRIVE_FIXED; exclude mapped drives and removable media
}

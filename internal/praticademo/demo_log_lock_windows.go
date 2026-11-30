//go:build windows && amd64

package praticademo

import (
	"path/filepath"
	"syscall"
	"time"
)

// Only the empty lock file is exclusive. Explorer can read the diagnostic
// file while either this or another demo process is running.
func lockDemoLog(dir string) (func(), error) {
	path, err := syscall.UTF16PtrFromString(filepath.Join(dir, demoLogName+".lock"))
	if err != nil {
		return nil, err
	}
	const sharingViolation = syscall.Errno(32)
	for attempt := 0; ; attempt++ {
		h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			return func() { _ = syscall.CloseHandle(h) }, nil
		}
		if err != sharingViolation || attempt == 10 {
			return nil, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

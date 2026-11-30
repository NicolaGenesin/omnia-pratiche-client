//go:build !windows || !amd64

package praticademo

import "sync"

// The demo executable is Windows-only, but its log and protocol are tested
// with fixtures on other platforms.
var demoLogTestLock sync.Mutex

func lockDemoLog(_ string) (func(), error) {
	demoLogTestLock.Lock()
	return demoLogTestLock.Unlock, nil
}

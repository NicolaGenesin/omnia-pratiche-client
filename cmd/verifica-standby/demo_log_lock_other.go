//go:build !windows && demo_fill

package main

import "sync"

// The demo executable is Windows-only, but its log and protocol are tested
// with fixtures on other platforms.
var demoLogTestLock sync.Mutex

func lockDemoLog(_ string) (func(), error) {
	demoLogTestLock.Lock()
	return demoLogTestLock.Unlock, nil
}

//go:build windows && amd64 && embedded_uia

package praticademo

import _ "embed"

// Populated only by the checked release build.
//
//go:embed payload/agent-desktop.exe
var embeddedHelper []byte

//go:embed payload/LICENSE-agent-desktop.txt
var embeddedLicense string

//go:embed payload/NOTICE-agent-desktop.txt
var embeddedNotice string

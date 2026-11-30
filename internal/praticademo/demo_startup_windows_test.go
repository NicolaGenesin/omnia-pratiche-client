//go:build windows && amd64

package praticademo

import (
	"errors"
	"strings"
	"testing"
)

func TestEmbeddedHelperContract(t *testing.T) {
	if len(embeddedHelper) > 0 {
		ui, err := OpenUI()
		if err != nil {
			t.Fatal(err)
		}
		ui.Close()
		license, err := License()
		if err != nil || !strings.Contains(license, "Apache License") || !strings.Contains(license, "automatic focus disabled") {
			t.Fatal("missing embedded UIA attribution")
		}
	}
	saved := expectedHelper
	expectedHelper = ""
	t.Cleanup(func() { expectedHelper = saved })
	if ui, err := OpenUI(); ui != nil || !errors.Is(err, errHelperUnavailable) {
		t.Fatal("accepted an unpinned helper")
	}
}

package praticademo

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var hwndID = regexp.MustCompile(`^w-[1-9][0-9]{0,19}$`)

type window struct {
	ID         string `json:"id"`
	PID        uint32 `json:"pid"`
	Instance   string `json:"process_instance"`
	Focused    bool   `json:"is_focused"`
	Accessible bool   `json:"accessible"`
	Visible    *bool  `json:"visible"`
	Minimized  *bool  `json:"minimized"`
	Title      string `json:"title"`
	App        string `json:"app_name"`
}

// At v1.3.1 list-windows has an array directly under data, unlike snapshot.
func decodeResponse(raw []byte, command string, into any) error {
	var env struct {
		OK      bool            `json:"ok"`
		Command string          `json:"command"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &env) != nil || !env.OK || env.Command != command || bytes.Equal(env.Data, []byte("null")) || json.Unmarshal(env.Data, into) != nil {
		return errors.New("invalid helper response")
	}
	return nil
}

type snap struct {
	SnapshotID       string `json:"snapshot_id"`
	Complete         bool   `json:"complete"`
	Truncated        bool   `json:"truncated"`
	IdentityUnproven bool   `json:"identity_unproven"`
	Tree             node   `json:"tree"`
	Window           window `json:"window"`
}

// app_name in the pinned Windows inventory is the process image name. A
// browser tab or document whose title contains “Buffetti Pratica” is not it.
func praticaImage(app string) bool {
	app = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(app)), ".exe")
	// Buffetti Pratica on the DEMO workstation uses Prauto.exe. Match the
	// exact image stem, not a title, substring, or separator-normalized name.
	if app == "prauto" {
		return true
	}
	switch strings.Join(strings.FieldsFunc(app, func(r rune) bool { return r == ' ' || r == '-' || r == '_' }), "") {
	case "pratica", "buffettipratica", "praticabuffetti", "dylogpratica", "praticadylog":
		return true
	}
	return false
}

func targetIdentity(w window) bool {
	return w.PID != 0 && w.Instance != "" && hwndID.MatchString(w.ID) && praticaImage(w.App)
}

func usableWindow(w window) bool {
	return w.Accessible && w.Visible != nil && *w.Visible && w.Minimized != nil && !*w.Minimized
}

const maxPraticaWindows = 6

func candidates(list []window) ([]window, Phase) {
	var found []window
	seen := make(map[string]bool)
	for _, w := range list {
		if !praticaImage(w.App) {
			continue
		}
		if len(found) == maxPraticaWindows || seen[w.ID] {
			return nil, WindowAmbiguous
		}
		if !targetIdentity(w) || !usableWindow(w) {
			return nil, WindowUnavailable
		}
		seen[w.ID] = true
		found = append(found, w)
	}
	if len(found) == 0 {
		return nil, WindowNotFound
	}
	return found, ""
}

func sameCandidates(expected, live []window) bool {
	if len(expected) != len(live) {
		return false
	}
	for _, w := range expected {
		matched := false
		for _, current := range live {
			if sameWindow(w, current) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func sameWindow(a, b window) bool {
	return targetIdentity(a) && targetIdentity(b) && usableWindow(a) && usableWindow(b) &&
		a.ID == b.ID && a.PID == b.PID && a.Instance == b.Instance && a.Title == b.Title && a.App == b.App
}

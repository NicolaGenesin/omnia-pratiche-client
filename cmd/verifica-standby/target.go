package main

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

func candidate(w window) bool {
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
		if !w.Focused || !w.Accessible || w.PID == 0 || !hwndID.MatchString(w.ID) || !candidate(w) {
			continue
		}
		if found.ID != "" {
			return window{}, false
		}
		found = w
	}
	return found, found.ID != ""
}

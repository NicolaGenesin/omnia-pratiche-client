package main

import "testing"

// The pinned list-windows command serializes Vec<WindowInfo> directly, not
// an object containing a windows property. This guards the v0.2.5 regression.
func TestListWindowsEnvelope(t *testing.T) {
	const good = `{"ok":true,"command":"list-windows","data":[{"id":"w-42","pid":7,"process_instance":"fixture-7","title":"Nuova immatricolazione","app_name":"Buffetti Pratica","is_focused":true,"accessible":true}]}`
	var list []window
	if err := decodeResponse([]byte(good), "list-windows", &list); err != nil {
		t.Fatal(err)
	}
	if got, ok := target(list); !ok || got.ID != "w-42" || got.PID != 7 || got.Instance != "fixture-7" {
		t.Fatalf("target=(%+v, %t)", got, ok)
	}
	for _, s := range []string{
		`{"ok":true,"command":"list-windows","data":{"windows":[]}}`,
		`{"ok":true,"command":"list-windows","data":null}`,
		`{"ok":true,"command":"list-windows"}`,
		`{"ok":true,"command":"snapshot","data":[]}`,
		`{"ok":false,"command":"list-windows","data":[]}`,
	} {
		if err := decodeResponse([]byte(s), "list-windows", &list); err == nil {
			t.Fatalf("accepted invalid envelope %s", s)
		}
	}
	if err := decodeResponse([]byte(`{"ok":true,"command":"list-windows","data":[]}`), "list-windows", &list); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty inventory = %v (%v)", list, err)
	}
}

func TestTargetFailsClosed(t *testing.T) {
	w := window{ID: "w-42", PID: 7, Instance: "fixture", Title: "Nuova immatricolazione", App: "Buffetti Pratica", Focused: true, Accessible: true}
	other := w
	other.ID = "w-43"
	unrelated := w
	unrelated.Title = "Editor"
	unrelated.App = "Notepad"
	background := w
	background.Focused = false
	inaccessible := w
	inaccessible.Accessible = false
	malformed := w
	malformed.ID = "w-042"
	for name, list := range map[string][]window{
		"ambiguous": {w, other}, "unrelated": {unrelated}, "background": {background}, "inaccessible": {inaccessible}, "malformed": {malformed},
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := target(list); ok {
				t.Fatal("unexpected target")
			}
		})
	}
}

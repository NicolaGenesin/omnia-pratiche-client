package praticademo

import "testing"

// The pinned list-windows command serializes Vec<WindowInfo> directly, not
// an object containing a windows property. This guards the v0.2.5 regression.
func TestListWindowsEnvelope(t *testing.T) {
	const good = `{"ok":true,"command":"list-windows","data":[{"id":"w-77","pid":2,"title":"Prauto.exe - Dashboard","app_name":"msedge.exe","is_focused":true,"accessible":true,"visible":true,"minimized":false},{"id":"w-42","pid":7,"process_instance":"fixture-7","title":"Passaggio di proprietà","app_name":"Prauto.exe","is_focused":false,"accessible":true,"visible":true,"minimized":false}]}`
	var list []window
	if err := decodeResponse([]byte(good), "list-windows", &list); err != nil {
		t.Fatal(err)
	}
	if got, reason := candidates(list); reason != "" || len(got) != 1 || got[0].ID != "w-42" || got[0].PID != 7 || got[0].Instance != "fixture-7" || got[0].Focused {
		t.Fatalf("candidates=(%+v, %q)", got, reason)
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

func boolPtr(value bool) *bool { return &value }

func targetFixture() window {
	return window{ID: "w-42", PID: 7, Instance: "fixture", Title: "Passaggio di proprietà", App: "Prauto.exe", Accessible: true, Visible: boolPtr(true), Minimized: boolPtr(false)}
}

func TestPrautoImageIsAnExactBasename(t *testing.T) {
	for _, app := range []string{"Prauto.exe", "PRAUTO.EXE", "prauto", "Pratica.exe"} {
		if !praticaImage(app) {
			t.Errorf("expected to recognize %q", app)
		}
	}
	for _, app := range []string{"other-prauto.exe", "prauto-helper.exe", "pr_auto.exe", "prauto.exe.exe", `C:\\Test\\Prauto.exe`, "msedge.exe"} {
		if praticaImage(app) {
			t.Errorf("unexpectedly recognized %q", app)
		}
	}
}

func TestTargetFailsClosed(t *testing.T) {
	w := targetFixture()

	unrelated := w
	unrelated.Title = "Buffetti Pratica - Passaggio di proprietà"
	unrelated.App = "msedge.exe"
	inaccessible := w
	inaccessible.Accessible = false
	minimized := w
	minimized.Minimized = boolPtr(true)
	unknown := w
	unknown.Minimized = nil
	noInstance := w
	noInstance.Instance = ""
	malformed := w
	malformed.ID = "w-042"
	for name, list := range map[string][]window{
		"duplicate ID": {w, w}, "unrelated": {unrelated}, "minimized": {minimized},
		"other window not accessible": {w, {ID: "w-43", App: "Prauto.exe"}}, "inaccessible": {inaccessible},
		"malformed": {malformed}, "unknown": {unknown}, "no instance": {noInstance},
	} {
		t.Run(name, func(t *testing.T) {
			if _, reason := candidates(list); reason == "" {
				t.Fatal("unexpected target")
			}
		})
	}
}

func TestWindowIdentityIgnoresFocusNotReplacements(t *testing.T) {
	w, current := targetFixture(), targetFixture()
	current.Focused = true
	if !sameWindow(w, current) || !sameWindow(current, w) {
		t.Fatal("focus change invalidated stable target")
	}
	for _, change := range []func(*window){
		func(w *window) { w.ID = "w-43" }, func(w *window) { w.PID++ }, func(w *window) { w.Instance = "new" },
		func(w *window) { w.Title = "other" }, func(w *window) { w.App = "Dylog Pratica" }, func(w *window) { w.Visible = boolPtr(false) },
	} {
		next := current
		change(&next)
		if sameWindow(w, next) {
			t.Fatal("changed window accepted")
		}
	}
}

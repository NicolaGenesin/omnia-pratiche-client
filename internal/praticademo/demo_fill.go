package praticademo

import (
	"regexp"
	"strings"
)

var vinRE = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)
var snapshotRE = regexp.MustCompile(`^[A-Za-z0-9_-]{3,64}$`)
var localRefRE = regexp.MustCompile(`^e[1-9][0-9]{0,8}$`)

// ValidVIN checks the only accepted field value; values are never normalized.
func ValidVIN(value string) bool { return vinRE.MatchString(value) }

func normalized(s string) string {
	s = strings.NewReplacer("à", "a", "’", "'", "&", "", "\u00a0", " ").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(strings.Trim(s, " :*\t\r\n")), " ")
}

func matchesVIN(name string) bool {
	switch normalized(name) {
	case "telaio", "numero telaio", "numero di telaio", "n. telaio", "n° telaio", "nº telaio", "vin", "telaio (vin)", "numero di telaio (vin)", "(e) telaio", "(e) numero di telaio", "e - numero di telaio", "(e) numero telaio":
		return true
	}
	return false
}

func hasState(n node, values ...string) bool {
	for _, s := range n.States {
		for _, v := range values {
			if s == v {
				return true
			}
		}
	}
	return false
}

type demoField struct{ ref string }

func onlyVIN(s snap, expected window) (demoField, Phase) {
	if s.IdentityUnproven || s.Window.ID != expected.ID || s.Window.Title != expected.Title || !snapshotRE.MatchString(s.SnapshotID) {
		return demoField{}, SnapshotFailed
	}
	if !s.Complete || s.Truncated || s.Tree.Role == "" {
		return demoField{}, SnapshotFailed
	}
	var fields []node
	var standby []node
	title := normalized(expected.Title)
	isTransfer := strings.Contains(title, "passaggio di proprieta") && !strings.Contains(title, "immatricolazione")
	stack := []node{s.Tree}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n.Cut {
			return demoField{}, SnapshotFailed
		}
		if hasState(n, "hidden", "offscreen") {
			continue
		}
		stack = append(stack, n.Children...)
		if (n.Role == "checkbox" || n.Role == "switch") && normalized(n.Name) == "standby" {
			standby = append(standby, n)
		}
		if n.Role == "textfield" && matchesVIN(n.Name) {
			fields = append(fields, n)
		}
		switch n.Role {
		case "window", "dialog", "heading", "statictext", "group":
			if normalized(n.Name) == "passaggio di proprieta" {
				isTransfer = true
			}
		}
	}
	if !isTransfer || strings.Contains(title, "immatricolazione") {
		return demoField{}, WrongForm
	}
	if len(standby) != 1 || !hasState(standby[0], "checked") || hasState(standby[0], "mixed", "indeterminate", "unchecked", "disabled", "unavailable") {
		return demoField{}, StandbyUnverified
	}
	if len(fields) != 1 || hasState(fields[0], "disabled", "unavailable", "readonly", "read-only", "protected", "secure", "password") {
		return demoField{}, FieldUnavailable
	}
	prefix := "@" + s.SnapshotID + ":"
	if !strings.HasPrefix(fields[0].Ref, prefix) || !localRefRE.MatchString(strings.TrimPrefix(fields[0].Ref, prefix)) {
		return demoField{}, FieldUnavailable
	}
	return demoField{fields[0].Ref}, ""
}

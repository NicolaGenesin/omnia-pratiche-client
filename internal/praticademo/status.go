package praticademo

import "strings"

type node struct {
	Name          string   `json:"name"`
	Ref           string   `json:"ref_id"`
	Role          string   `json:"role"`
	States        []string `json:"states"`
	Children      []node   `json:"children"`
	Cut           bool     `json:"subtree_truncated"`
	ChildrenCount *uint32  `json:"children_count"`
}

func status(complete bool, root node) string {
	if !complete || root.Role == "" {
		return "Standby NON verificato: lettura incompleta della maschera."
	}
	found, checked := 0, false
	seen := []node{root}
	for len(seen) > 0 {
		n := seen[len(seen)-1]
		seen = seen[:len(seen)-1]
		if n.Cut {
			return "Standby NON verificato: lettura incompleta della maschera."
		}
		seen = append(seen, n.Children...)
		name := strings.NewReplacer(" ", "", "-", "", "_", "", "&", "", ":", "").Replace(strings.ToLower(strings.TrimSpace(n.Name)))
		if name != "standby" || (n.Role != "checkbox" && n.Role != "switch") {
			continue
		}
		on, ambiguous, hidden := false, false, false
		for _, s := range n.States {
			switch s {
			case "checked":
				on = true
			case "offscreen", "hidden":
				hidden = true
			case "mixed", "indeterminate", "unchecked":
				ambiguous = true
			}
		}
		if hidden {
			continue
		}
		found++
		checked = on && !ambiguous
	}
	switch {
	case found == 0:
		return "Standby NON verificato: non trovo una casella visibile con nome esatto Standby."
	case found > 1:
		return "Standby NON verificato: più caselle Standby visibili."
	case !checked:
		return "Standby NON verificato: non ho letto uno stato spuntato certo. Non procedere con la compilazione."
	default:
		return "Standby verificato: la casella risulta spuntata. Nessun dato modificato o inviato."
	}
}

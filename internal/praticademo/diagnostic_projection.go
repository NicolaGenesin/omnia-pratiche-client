package praticademo

const (
	diagnosticHidden = 1 << iota
	diagnosticDisabled
	diagnosticReadOnly
	diagnosticRequired
	diagnosticStandbyChecked
	diagnosticStandbyMixed
	diagnosticMissing
)

func flattenDiagnosticTree(root node, slot, budget int) (rows [][5]int, missing, limited bool) {
	if budget <= 0 {
		return nil, false, true
	}
	var visit func(node, int)
	visit = func(n node, parent int) {
		index := len(rows)
		label := 0
		if parent >= 0 {
			label = diagnosticLabel(n)
		}
		flags := diagnosticFlags(n, label)
		// The pinned helper can report a complete logical-depth walk but
		// annotate skipped children at a depth boundary with children_count.
		if n.Cut || n.Role == "" || (n.ChildrenCount != nil && uint64(*n.ChildrenCount) > uint64(len(n.Children))) {
			flags |= diagnosticMissing
			missing = true
		}
		rows = append(rows, [5]int{slot, parent, diagnosticRole(n.Role), label, flags})
		for _, child := range n.Children {
			if len(rows) == budget {
				rows[index][4] |= diagnosticMissing
				limited = true
				break
			}
			visit(child, index)
		}
	}
	visit(root, -1)
	return rows, missing, limited
}

// No normalization, substring matching, or identifier inference. Only known
// technical labels on compatible roles, with top-level root names suppressed.
func diagnosticLabel(n node) int {
	switch n.Role {
	case "checkbox", "switch", "statictext":
		switch n.Name {
		case "Standby", "standby", "STANDBY":
			return 1
		}
	}
	switch n.Role {
	case "textfield", "statictext", "heading":
		switch n.Name {
		case "VIN", "Telaio", "Numero telaio", "Numero di telaio", "Telaio (VIN)", "Numero di telaio (VIN)":
			return 2
		}
	}
	switch n.Role {
	case "statictext", "heading", "group":
		switch n.Name {
		case "Passaggio di proprietà", "Passaggio di Proprietà", "PASSAGGIO DI PROPRIETÀ":
			return 3
		}
	}
	return 0
}

func diagnosticFlags(n node, label int) int {
	flags := 0
	for _, state := range n.States {
		switch state {
		case "hidden", "offscreen":
			flags |= diagnosticHidden
		case "disabled", "unavailable":
			flags |= diagnosticDisabled
		case "readonly", "read-only":
			flags |= diagnosticReadOnly
		case "required":
			flags |= diagnosticRequired
		case "checked":
			if label == 1 && (n.Role == "checkbox" || n.Role == "switch") {
				flags |= diagnosticStandbyChecked
			}
		case "mixed", "indeterminate":
			if label == 1 && (n.Role == "checkbox" || n.Role == "switch") {
				flags |= diagnosticStandbyMixed
			}
		}
	}
	return flags
}

func diagnosticRole(role string) int {
	switch role {
	case "window":
		return 1
	case "dialog":
		return 2
	case "group":
		return 3
	case "statictext":
		return 4
	case "heading":
		return 5
	case "textfield":
		return 6
	case "button":
		return 7
	case "checkbox":
		return 8
	case "switch":
		return 9
	case "combobox":
		return 10
	case "radiobutton":
		return 11
	case "menu":
		return 12
	case "menuitem":
		return 13
	case "list":
		return 14
	case "listbox":
		return 15
	case "option":
		return 16
	case "tablist":
		return 17
	case "tab":
		return 18
	case "grid":
		return 19
	case "table":
		return 20
	case "row":
		return 21
	case "cell":
		return 22
	case "column":
		return 23
	case "toolbar":
		return 24
	case "status":
		return 25
	case "outline":
		return 26
	case "treeitem":
		return 27
	case "scrollbar":
		return 28
	case "document":
		return 29
	case "link":
		return 30
	case "image":
		return 31
	default:
		return 0
	}
}

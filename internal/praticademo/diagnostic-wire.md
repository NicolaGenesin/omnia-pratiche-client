# Prauto diagnostic wire codebook

Windows amd64 `CaptureDiagnostic(ctx)` returns `([][5]int, string)`. It has no transport, scheduling, credentials, or write authorization. It allows only `list-windows` and explicitly window-scoped `snapshot`, using the existing bounded normal and complete-retry forms. `ready` means every observed Prauto window returned a complete structural snapshot within the wire budget. `incomplete` means no target, helper/inventory failure, ambiguous or changed inventory, an unread window, partial tree, identity not proven, or a limit. `paused` means the supplied context ended. Any of these except `ready` may be received without rows. None verifies form coverage, an empty value, Standby readiness, or write eligibility.

Each row is exactly `[w, p, r, l, b]`. `w` is a 1-based slot (1–6); Windows sorts matching windows by numeric handle locally, not focus order, and sends only per-capture slots. More than six, malformed/duplicate handles, or loss of inventory confirmation suppress the entire sample rather than guessing. There are at most 1,536 rows across all windows, including metadata. Rows for each slot are contiguous:

- `[w, -2, status, 0, 0]`: window metadata; may occur alone if no tree was retained.
- `[w, -1, role, label, flags]`: the root, if present, with window-local node index 0.
- `[w, parent, role, label, flags]`: each descendant in pre-order, whose `parent` is an earlier zero-based node index in this slot (metadata does not count).

## Window status (`p = -2`)

| `r` | Meaning |
|---:|---|
| 0 | Complete structural window tree |
| 1 | Unavailable: inaccessible, hidden, minimized, or those properties unknown |
| 2 | Window owner PID/process instance not proven |
| 3 | Snapshot failed (includes invalid response; no raw error text) |
| 4 | Snapshot identity/scope mismatch or invalid snapshot ID; no tree retained |
| 5 | No usable root node |
| 6 | Root is hidden/offscreen |
| 7 | Helper reported incomplete/truncated capture |
| 8 | Helper reported identity unproven |
| 9 | Subtree missing/truncated or a node role could not be read |
| 10 | Projection hit the row limit |
| 11 | Snapshot timed out |
| 12–15 | Reserved |

A successful complete retry replaces the first snapshot. If the retry yields no useful tree, a still-scoped partial first snapshot may be retained, unless the retry explicitly mismatches scope/identity or the inventory changes. When multiple issues apply, codes 8, 7, 6, and 9 take precedence in that order over the local limit 10; node bit 64 still marks known subtree omissions, including where the projector stopped before an observed child. A partial response may contain unmarked unknown regions; it is not evidence that omitted controls are absent.

## Node codes (`p >= -1`)

Roles `r`: `0` unknown/unmapped, `1` window, `2` dialog, `3` group, `4` static text, `5` heading, `6` text field, `7` button, `8` checkbox, `9` switch, `10` combo box, `11` radio button, `12` menu, `13` menu item, `14` list, `15` list box, `16` option, `17` tab list, `18` tab, `19` grid, `20` table, `21` row, `22` cell, `23` column, `24` toolbar, `25` status, `26` outline, `27` tree item, `28` scrollbar, `29` document, `30` link, `31` image.

Labels `l`: `0` unknown/suppressed, `1` Standby marker (checkbox, switch, static text), `2` VIN/chassis marker (text field, static text, heading), `3` transfer-of-ownership marker (group, heading, static text), `4–15` reserved. These are exact, role-gated literals in `diagnostic_projection.go`, not fuzzy matches, not control IDs, not window titles; root labels are always zero. The markers serve only to help interpret structure.

Flags `b` are ORed: `1` hidden/offscreen, `2` disabled/unavailable, `4` read-only, `8` required, `16` explicitly checked (allowlisted Standby toggle only), `32` mixed/indeterminate (allowlisted Standby toggle only), `64` missing/truncated subtree or missing node metadata. An absent bit is not proof of the opposite. Focus and other UI states are omitted. No raw text, values, names, references, IDs, coordinates, or helper errors are serialized. The raw tree is read locally in memory; the pinned helper's own reference state is isolated to its private temporary home, removed when the capture exits.

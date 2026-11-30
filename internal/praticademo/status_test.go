package praticademo

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStandby(t *testing.T) {
	for _, c := range []struct {
		tree         string
		complete, ok bool
	}{
		{`{"role":"window","children":[{"role":"checkbox","name":"Stand-by","states":["checked"]}]}`, true, true},
		{`{"role":"window","children":[{"role":"switch","name":"Standby","states":["checked"]}]}`, true, true},
		{`{"role":"window","children":[{"role":"checkbox","name":"Standby","states":["checked"]}]}`, false, false},
		{`{"role":"window","children":[{"role":"checkbox","name":"Standby","states":["checked","mixed"]}]}`, true, false},
		{`{"role":"window","children":[{"role":"checkbox","name":"Standby","states":["checked","offscreen"]}]}`, true, false},
		{`{"role":"window","children":[{"role":"statictext","name":"Standby","states":["checked"]}]}`, true, false},
		{`{"role":"window","children":[{"role":"checkbox","name":"Standby"}]}`, true, false},
		{`{"role":"window","children":[{"role":"checkbox","name":"Standby","states":["checked"]},{"role":"checkbox","name":"Standby"}]}`, true, false},
		{`{"role":"window","children":[{"role":"checkbox","name":"Standby","states":["checked"]},{"role":"group","subtree_truncated":true}]}`, true, false},
	} {
		var n node
		if err := json.Unmarshal([]byte(c.tree), &n); err != nil {
			t.Fatal(err)
		}
		if r := status(c.complete, n); strings.HasPrefix(r, "Standby verificato:") != c.ok {
			t.Fatalf("%s: %s", c.tree, r)
		}
	}
}

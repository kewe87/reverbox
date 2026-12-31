package seccheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddonIsolation(t *testing.T) {
	check := func(record string) []Item {
		t.Helper()
		root := t.TempDir()
		if record != "" {
			p := filepath.Join(root, "run/techo5-addons/.sandbox.json")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(record), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var items []Item
		checkAddonIsolation(Env{Root: root}, func(id, cat string, st Status, detail string) {
			items = append(items, Item{id, cat, st, detail})
		})
		return items
	}
	for _, record := range []string{"", `{"addons":{}}`} {
		if got := check(record); len(got) != 0 {
			t.Errorf("%q: %+v", record, got)
		}
	}
	got := check(`{"addons":{"reverbox-view":{"level":"strict"},"x":{"level":"compatible"}}}`)
	if len(got) != 1 || got[0].Status != Pass || got[0].Detail != "isolated: reverbox-view (strict), x (compatible)" {
		t.Errorf("all boxed: %+v", got)
	}
	for record, want := range map[string]string{
		`{"addons":{"a":{"level":"strict","off":true}}}`:                          "switched off",
		`{"addons":{"a":{"level":"strict","missing":["seccomp filter"]}}}`:        "lacks seccomp filter",
		`{"addons":{"a":{"level":"strict","problem":"pivot_root: nope"}},"b":{}}`: "could not be isolated",
		`{"addons":`: "does not read",
	} {
		if got := check(record); len(got) != 1 || got[0].Status != Fail || !strings.Contains(got[0].Detail, want) {
			t.Errorf("%s: %+v", record, got)
		}
	}
}

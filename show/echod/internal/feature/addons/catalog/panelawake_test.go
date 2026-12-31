package catalog

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// panel.awake (panelawake1) is a home view's: it needs panel.home and its own level, so that an older
// device is not offered the version.
func TestPanelAwakeVersion(t *testing.T) {
	if !slices.Contains(Features, addonapi.LevelPanelAwake1) {
		t.Fatalf("Features does not include %q", addonapi.LevelPanelAwake1)
	}
	parse := func(change func(v *Version)) error {
		c, a := valid(), meals()
		v := &a.Versions[0]
		v.Capabilities = append(v.Capabilities, addonapi.CapScreen, addonapi.CapPanel, addonapi.CapPanelHome, addonapi.CapPanelAwake)
		v.Requires = append(v.Requires, addonapi.LevelScreen1, addonapi.LevelPanel1, addonapi.LevelPanelHome1, addonapi.LevelPanelAwake1)
		if change != nil {
			change(v)
		}
		c.Addons = append(c.Addons, a)
		b, _ := json.Marshal(c)
		_, err := ParseKnown(b)
		return err
	}
	if err := parse(nil); err != nil {
		t.Fatalf("a panel.awake version: %v", err)
	}
	for name, change := range map[string]func(v *Version){
		"without panel.home": func(v *Version) {
			v.Capabilities = slices.DeleteFunc(v.Capabilities, func(c string) bool { return c == addonapi.CapPanelHome })
			v.Requires = slices.DeleteFunc(v.Requires, func(l string) bool { return l == addonapi.LevelPanelHome1 })
		},
		"no panelawake1 in requires": func(v *Version) {
			v.Requires = slices.DeleteFunc(v.Requires, func(l string) bool { return l == addonapi.LevelPanelAwake1 })
		},
	} {
		if err := parse(change); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

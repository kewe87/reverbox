//go:build reverbox && panel

package all

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// A panel keeps its place in Home Assistant across the change to this edition: the same package and
// files directory, and every entity and action it had, but for those of what the edition does not carry.

// dropped is what the edition does not carry (component/profile_reverbox.go), and two controls that did
// nothing on a panel: they are stages of an Echo's driver tuning (speaker.ToneAvailable).
var dropped = map[string]string{
	"Number bass":                         "no effect on a panel",
	"Number treble":                       "no effect on a panel",
	"action deck_press":                   "OBS deck",
	"Switch baby_monitor":                 "baby monitor",
	"BinarySensor baby_monitor_listening": "baby monitor",
	"Select baby_monitor_light":           "baby monitor",
	"Switch cast":                         "Cast",
	"TextSensor cast_state":               "Cast",
	"action cast_key":                     "Cast",
	"Switch snapcast":                     "Snapcast",
	"Text snapcast_server":                "Snapcast",
	"TextSensor snapcast_state":           "Snapcast",
	"Switch remote_api":                   "remote API",
	"Switch settings_sharing":             "settings sharing",
	"action copy_settings":                "settings sharing",
	"Switch tessera_screen":               "Tessera",
}

// ifRead are offered only where the tablet lets an app read them, so a test machine may have none.
var ifRead = []string{"cpu_temperature", "radio_temperature", "load_average", "wifi_signal",
	"wifi_received", "wifi_sent", "wifi_reconnects", "lux"}

// before reads the old panel's list.
func before(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/panel-53e3550a8.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] == "#" {
			continue
		}
		for _, id := range f[1:] {
			out = append(out, f[0]+" "+id)
		}
	}
	return out
}

// now is what this build gives Home Assistant for a panel set up before.
func now() []string {
	var out []string
	c := config.Defaults()
	for _, e := range component.Profile(component.Default().Entities(), c) {
		out = append(out, reflect.TypeOf(e).Elem().Name()+" "+objectID(e))
	}
	for _, a := range component.Default().Actions() {
		out = append(out, "action "+a.Name)
	}
	return out
}

func TestAPanelKeepsItsEntities(t *testing.T) {
	old, new := before(t), now()
	var kept, gone, added []string
	for _, id := range old {
		_, out := dropped[id]
		switch here := slices.Contains(new, id); {
		case here && out:
			t.Errorf("%s is listed as dropped and is still there", id)
		case here:
			kept = append(kept, id)
		case out:
			gone = append(gone, id)
		case !slices.Contains(ifRead, strings.Fields(id)[1]):
			t.Errorf("%s is gone", id)
		}
	}
	for _, id := range new {
		if !slices.Contains(old, id) {
			added = append(added, id)
		}
	}
	for id := range dropped {
		if !slices.Contains(old, id) {
			t.Errorf("%s was never there", id)
		}
	}
	slices.Sort(added)
	t.Log(fmt.Sprintf("before %d, kept %d, dropped %d, new %d: %s",
		len(old), len(kept), len(gone), len(added), strings.Join(added, ", ")))
}

func TestAPanelKeepsItsIdentity(t *testing.T) {
	t.Setenv("HOME", "/data/user/0/app.techo5.panel/files")
	for name, is := range map[string][2]string{
		"package":          {layout.PackageName, "app.techo5.panel"},
		"files directory":  {layout.StateDir, "/data/user/0/app.techo5.panel/files"},
		"log file":         {layout.LogPath, "/data/user/0/app.techo5.panel/files/techo5.log"},
		"log tag":          {layout.LogTag, "techo5"},
		"project's maker":  {layout.Manufacturer, "TECHO5"},
		"maker a person":   {layout.Product, "Reverbox"},
		"model":            {layout.Model, "Reverbox Panel (Android)"},
		"new panel's name": {layout.DefaultName, "Reverbox Panel"},
	} {
		if is[0] != is[1] {
			t.Errorf("%s = %q, want %q", name, is[0], is[1])
		}
	}
}

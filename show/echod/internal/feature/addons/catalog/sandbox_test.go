package catalog

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// What an add-on says of its isolation is read, held to the known words, required of the device and
// the same in its manifest and its listing.
func TestSandbox(t *testing.T) {
	manifest := func(sandbox string) string {
		return `{"id":"techo5-plex","version":"0.1.0","command":["techo5-plex"],"memory_mb":40,
		"ports":[{"proto":"tcp","port":32500,"why":"a"},{"proto":"tcp","port":32501,"why":"b"},{"proto":"udp","from":32410,"to":32414,"why":"c"}],
		"sandbox":` + sandbox + `}`
	}
	good := `{"level":"strict","network":"home-assistant","hosts_from":["address"],"peers_from":["camera_hosts"]}`
	m, err := ParseManifest([]byte(manifest(good)))
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"an unknown level":       `{"level":"none"}`,
		"an unknown network":     `{"network":"lan"}`,
		"an unknown key":         `{"capabilities":["net_admin"]}`,
		"hosts for the internet": `{"network":"internet","hosts_from":["address"]}`,
		"an empty setting":       `{"network":"home-assistant","hosts_from":[""]}`,
		"too many settings":      `{"network":"home-assistant","peers_from":["a","b","c","d","e","f","g","h","i"]}`,
	} {
		if _, err := ParseManifest([]byte(manifest(bad))); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	rooted := strings.Replace(manifest(`{"level":"strict"}`), `"memory_mb":40,`, `"memory_mb":40,"root":true,`, 1)
	if _, err := ParseManifest([]byte(rooted)); err == nil || !strings.Contains(err.Error(), "root") {
		t.Errorf("an add-on running as root with a sandbox: %v", err)
	}

	listed := plexVersion("0.1.0")
	if err := m.Matches("techo5-plex", listed, "arm"); err == nil {
		t.Error("a manifest with an isolation its listing does not say matched")
	}
	listed.Sandbox = m.Sandbox
	if err := m.Matches("techo5-plex", listed, "arm"); err != nil {
		t.Errorf("one that says the same: %v", err)
	}
	if !slices.Contains(listed.uses(), addonapi.LevelSandbox1) || slices.Contains(plexVersion("0.1.0").uses(), addonapi.LevelSandbox1) {
		t.Errorf("uses: %q", listed.uses())
	}
	if !slices.Contains(Features, addonapi.LevelSandbox1) {
		t.Error("this build does not offer sandbox1")
	}

	// A listing that uses it has to require it, so that a device that cannot read it passes it over.
	a := plex()
	a.Versions[0].Sandbox = m.Sandbox
	for _, c := range []struct {
		requires []string
		ok       bool
	}{{nil, false}, {[]string{addonapi.LevelSandbox1}, true}} {
		a.Versions[0].Requires = c.requires
		b, err := json.Marshal(Catalog{Format: 2, Serial: 3, Addons: []Addon{a}})
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := Parse(b)
		got := err == nil && len(parsed.Addons) == 1 && len(parsed.Addons[0].Versions) == 1
		if got != c.ok {
			t.Errorf("requiring %q: read %t (%v), want %t", c.requires, got, err, c.ok)
		}
	}
}

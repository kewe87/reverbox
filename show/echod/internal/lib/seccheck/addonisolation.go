package seccheck

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
)

// checkAddonIsolation says whether the running add-ons got the box the daemon builds for them, from
// the daemon's record (feature/addons). There is no item while no add-on runs in one.
func checkAddonIsolation(env Env, add func(string, string, Status, string)) {
	b, err := os.ReadFile(env.path("run/techo5-addons/.sandbox.json"))
	if err != nil {
		return
	}
	var rec struct {
		Addons map[string]struct {
			Level   string   `json:"level"`
			Missing []string `json:"missing"`
			Off     bool     `json:"off"`
			Problem string   `json:"problem"`
		} `json:"addons"`
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		add("addon_isolation", "security", Fail, "the record of the add-ons' isolation does not read: "+err.Error())
		return
	}
	var bad, ok []string
	for id, a := range rec.Addons {
		switch {
		case a.Off:
			bad = append(bad, id+": isolation switched off on the device")
		case a.Problem != "":
			bad = append(bad, id+": could not be isolated, not running ("+a.Problem+")")
		case len(a.Missing) > 0:
			bad = append(bad, id+": this kernel lacks "+strings.Join(a.Missing, ", "))
		default:
			ok = append(ok, id+" ("+a.Level+")")
		}
	}
	slices.Sort(bad)
	slices.Sort(ok)
	switch {
	case len(bad) > 0:
		add("addon_isolation", "security", Fail, strings.Join(bad, "; "))
	case len(ok) > 0:
		add("addon_isolation", "security", Pass, "isolated: "+strings.Join(ok, ", "))
	}
}

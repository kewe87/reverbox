package addons

import (
	"net/netip"
	"os"
	"strings"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The refused connections of an add-on held by the firewall, for its access history (access.go).

// recentStamps is, by refused address, the times the kernel lists for it (xt_recent): one for each
// packet, up to the list's own limit.
func recentStamps(tool string, uid uint32) map[netip.Addr][]string {
	b, err := os.ReadFile(recentDir + "/" + recentName(tool, uid))
	if err != nil {
		return nil
	}
	out := map[netip.Addr][]string{}
	for _, line := range strings.Split(string(b), "\n") {
		first, rest, _ := strings.Cut(line, " ")
		s, ok := strings.CutPrefix(first, "src=") // "src" is the list's word, the address is the destination
		if !ok {
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			continue
		}
		_, times, ok := strings.Cut(rest, "oldest_pkt: ")
		if !ok {
			continue
		}
		_, times, _ = strings.Cut(times, " ")
		for _, t := range strings.Split(times, ",") {
			if t = strings.TrimSpace(t); t != "" {
				out[a] = append(out[a], t)
			}
		}
	}
	return out
}

// noteRefused puts more refused packets of tool into the history: by address where the kernel kept it,
// and the rest without one.
func (i *isolation) noteRefused(tool string, more uint64) {
	if i.stamps == nil {
		i.stamps = map[string]map[string]bool{}
	}
	before, now := i.stamps[tool], map[string]bool{}
	left := more
	lan := localNets()
	for a, times := range recentStamps(tool, i.uid) {
		var n uint64
		for _, t := range times {
			key := a.String() + " " + t
			if !before[key] && !now[key] {
				n++
			}
			now[key] = true
		}
		if n = min(n, left); n == 0 {
			continue
		}
		left -= n
		i.m.history.add(i.id, refusedRight(a, lan), a.String(), true, false, n)
	}
	i.stamps[tool] = now
	i.m.history.add(i.id, AccessNet, "", true, false, left)
}

// refusedRight is the right that would have let a connection to a through.
func refusedRight(a netip.Addr, lan []netip.Prefix) string {
	switch {
	case a.IsLoopback():
		return addonapi.CapNetDevice
	case homeAddress(a, lan):
		return addonapi.CapNetLocal
	}
	return addonapi.CapNetInternet
}

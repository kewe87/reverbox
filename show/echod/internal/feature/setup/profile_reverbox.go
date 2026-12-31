//go:build reverbox

package setup

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/web"
)

// The setup page in the Reverbox edition (component/profile_reverbox.go).

// showAllForm is the form's and its card's name.
const showAllForm = "showall"

func init() {
	web.VPNMissing = func() bool { return !component.Shipped("tailscale") }
	tabFor[showAllForm] = "system"
	saves[showAllForm] = func(r *http.Request) string {
		if err := component.SetShowAll(r.PostFormValue("showall") == "yes"); err != nil {
			return tr("reverbox_show_all_not_saved")
		}
		return ""
	}
}

// profilePage finishes a tab as it was drawn: the cards the profile keeps out of sight are taken out,
// and fields of cards that stay are hidden by style, so that saving a form keeps what they held. The
// System tab ends with "Show all settings".
func profilePage(w http.ResponseWriter, token, tab string) {
	s, ok := w.(*sectionWriter)
	if !ok {
		return
	}
	var cards []string
	for _, g := range component.ProfileHidden(config.Get()) {
		cards = append(cards, g.Cards...)
	}
	trimCards(s, cards)
	if tab == "system" {
		showAllSection(s, token)
	}
	if len(s.cards) > 0 {
		fmt.Fprint(s, profileStyle())
	}
}

// railItems are, for the tabs whose line in the rail names things a profile can keep out of sight, what
// the line lists, in its order, each with the groups it stands for. It goes unnamed when all of them are
// out of sight; one with no group is always named.
var railItems = map[string][][]string{
	"sound":   {nil, nil, {"radio"}, nil},
	"screen":  {nil, {"looks"}, {"dashboard"}, {"slideshow"}},
	"network": {nil, nil, {"tailscale", "netbird"}},
	"privacy": {nil, {"baby"}, nil},
}

// profileBlurb is the tab's line in the rail without what is out of sight. Every language lists the
// items in the same order, between commas (Japanese between its own).
func profileBlurb(tab, blurb string) string {
	items := railItems[tab]
	sep := ", "
	if strings.Contains(blurb, "、") {
		sep = "、"
	}
	parts := strings.Split(blurb, sep)
	if len(parts) != len(items) {
		return blurb
	}
	var named []string
	for i, groups := range items {
		if len(groups) == 0 || slices.ContainsFunc(groups, func(g string) bool { return !component.ProfileHides(g) }) {
			named = append(named, parts[i])
		}
	}
	return strings.Join(named, sep)
}

var heading = regexp.MustCompile(`<h3>[^<]*</h3>`)

// trimCards takes the named cards out of the drawn tab, and every group heading left with nothing under it.
func trimCards(s *sectionWriter, names []string) {
	body := s.body.String()
	cut := make([]bool, len(body))
	kept := s.cards[:0:0]
	for _, c := range s.cards {
		if slices.Contains(names, c.name) && c.end > c.start {
			for i := c.start; i < c.end; i++ {
				cut[i] = true
			}
			continue
		}
		kept = append(kept, c)
	}
	heads := heading.FindAllStringIndex(body, -1)
	for i, h := range heads {
		next := len(body)
		if i+1 < len(heads) {
			next = heads[i+1][0]
		}
		empty := true
		for j := h[1]; j < next && empty; j++ {
			empty = cut[j] || strings.IndexByte(" \t\r\n", body[j]) >= 0
		}
		if empty {
			for j := h[0]; j < h[1]; j++ {
				cut[j] = true
			}
		}
	}
	// at[i] is where byte i of the old body is in the new one.
	at := make([]int, len(body)+1)
	var out strings.Builder
	for i := range len(body) {
		at[i] = out.Len()
		if !cut[i] {
			out.WriteByte(body[i])
		}
	}
	at[len(body)] = out.Len()
	for i := range kept {
		kept[i].start, kept[i].end = at[kept[i].start], at[kept[i].end]
	}
	s.cards = kept
	s.body.Reset()
	s.body.WriteString(out.String())
}

// addonTalkMinutes is the day's limit on an add-on's talk card: the edition has no Realtime voice card to
// set it on. The limit is the device's, the same on every card.
func addonTalkMinutes(w io.Writer, id string, rt config.Realtime) {
	id = html.EscapeString(id)
	fmt.Fprintf(w, `<label for="talkmin-%s">%s</label><input id="talkmin-%s" name="minutes" type="number" min="1" max="%d" value="%d">`,
		id, tr("web_realtime_minutes"), id, config.MaxDailyMinutes, rt.Daily())
}

// saveAddonTalkMinutes keeps the limit; a page open since before an update sends none, and it is left.
func saveAddonTalkMinutes(r *http.Request) string {
	v := strings.TrimSpace(r.PostFormValue("minutes"))
	if v == "" {
		return ""
	}
	minutes, err := strconv.Atoi(v)
	if err != nil || minutes < 1 || minutes > config.MaxDailyMinutes {
		return trf("web_realtime_minutes_range_d", config.MaxDailyMinutes)
	}
	if minutes == config.Get().Realtime.Daily() {
		return ""
	}
	if err := config.Set().Realtime().SetDailyMinutes(minutes); err != nil {
		return trf("web_realtime_could_not_save_s", err.Error())
	}
	return ""
}

func showAllSection(w io.Writer, token string) {
	rw, ok := w.(http.ResponseWriter)
	if !ok {
		return
	}
	on := config.Get().Profile.ShowAll
	sectionOpen(w, showAllForm, tr("reverbox_show_all"), onOff(on))
	fmt.Fprint(w, `<form method="post" action="/setup/save">`)
	hidden(rw, token, showAllForm)
	checked := ""
	if on {
		checked = " checked"
	}
	fmt.Fprintf(w, `<p><label><input type="checkbox" name="showall" value="yes" style="width:auto"%s> %s</label></p>
	 <p class="note">%s</p><p><button type="submit">%s</button></p></form>`,
		checked, tr("reverbox_show_all"), tr("reverbox_show_all_sub"), tr("web_save"))
	sectionClose(w)
}

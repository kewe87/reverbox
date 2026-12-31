//go:build reverbox && !dot

package display

import (
	"slices"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The screen's settings in the Reverbox edition (component/profile_reverbox.go).

func init() {
	component.HomeViewsOffered = func() bool {
		t := addonFacesNow.Load()
		return t != nil && len(t.panels) > 0
	}
}

// showAllRow is the General card's row for "Show all settings", homeViewRow the Display card's for Home
// view (homeview_reverbox.go).
const (
	showAllRow  = "showall"
	homeViewRow = "homeview"
)

// homeViewSettingRow is the Display card's row for Home view. A tap changes it.
func homeViewSettingRow() settingRow {
	row := settingRow{id: homeViewRow, label: tr("reverbox_home_view"), sub: tr("reverbox_home_view_sub"),
		kind: ctlChoice, value: tr("reverbox_standard")}
	if homeViewAddon() == "" {
		row.sub = tr("reverbox_home_view_none")
	} else if v, _ := homeViewWanted(config.Get()); v == config.HomeViewBrowser {
		row.value = tr("reverbox_browser")
	}
	return row
}

// profileCard is v without the rows the profile keeps out of sight, and without a heading that is left
// with none. The General card gets "Show all settings" at its head.
func profileCard(v cardView) cardView {
	var ids []string
	for _, g := range component.ProfileHidden(config.Get()) {
		ids = append(ids, g.Rows...)
	}
	rows := make([]settingRow, 0, len(v.rows)+1)
	if v.title == tr(categoryTitleKeys[catGeneral]) {
		rows = append(rows, settingRow{id: showAllRow, label: tr("reverbox_show_all"), sub: tr("reverbox_show_all_sub"),
			kind: ctlToggle, on: config.Get().Profile.ShowAll})
	}
	if v.title == tr(categoryTitleKeys[catDisplay]) {
		rows = append(rows, homeViewSettingRow())
	}
	// emptied is whether the group under the last heading lost rows and has none left.
	emptied := false
	drop := func() {
		if n := len(rows); emptied && n > 0 && rows[n-1].kind == ctlHeading {
			rows = slices.Delete(rows, n-1, n)
		}
		emptied = false
	}
	for _, r := range v.rows {
		if r.id != "" && component.ProfileMatch(ids, r.id) {
			emptied = true
			continue
		}
		if r.kind == ctlHeading {
			drop()
		}
		rows = append(rows, r)
	}
	drop()
	v.rows = rows
	v.blurb = profileBlurb(v.title, v.blurb)
	return v
}

// profileBlurb is the line under a category's title, without what is out of sight.
func profileBlurb(title, blurb string) string {
	hides := component.ProfileHides
	switch {
	case title == tr(categoryTitleKeys[catDisplay]) && (hides("looks") || hides("weather")):
		return tr("reverbox_blurb_display")
	case title == tr(categoryTitleKeys[catConnections]) && hides("cast"):
		return tr("ui_wi_fi_bluetooth_and_the_bluetooth_proxy")
	case title == tr(categoryTitleKeys[catGeneral]) && hides("weather"):
		return tr("reverbox_blurb_general")
	}
	return blurb
}

// profileSaid is what to say where line, the first run's line for key, would be said: another line where
// that one names something the profile keeps out of sight.
func profileSaid(key, line string) string {
	hides := func(groups ...string) bool { return slices.ContainsFunc(groups, component.ProfileHides) }
	switch {
	case key == "firstrun_welcome_settings" && hides("radio", "looks"):
		return tr("reverbox_welcome_settings")
	case key == "firstrun_welcome_home" && hides("dashboard", "slideshow"):
		return tr("reverbox_welcome_home")
	case key == "firstrun_wifi_needed" && hides("radio", "weather"):
		return tr("reverbox_wifi_needed")
	case key == "firstrun_home_alone" && hides("radio"):
		return tr("reverbox_home_alone")
	case key == "clocktap_assist_only":
		return tr("reverbox_clocktap_sub")
	}
	return line
}

// profileTap takes a tap on a row the profile added.
func (d *Display) profileTap(id string) bool {
	if id == homeViewRow {
		if homeViewAddon() == "" {
			return true // the row says why
		}
		v := config.HomeViewBrowser
		if now, _ := homeViewWanted(config.Get()); now == config.HomeViewBrowser {
			v = config.HomeViewStandard
		}
		homeViewSetting().choose(v)
		return true
	}
	if id != showAllRow {
		return false
	}
	_ = component.SetShowAll(!config.Get().Profile.ShowAll)
	d.wake()
	return true
}

// valueRoom is how much of a row's room its words leave for the value beside them, so it reads whole:
// its width, at most three fifths.
func valueRoom(width, room int) int { return min(width, room*3/5) }

// welcomeInset is how far the welcome card stands in from its usual edges, top and foot, on a panel h
// high whose layout takes only drawn of it: the card stays the layout's height, in the middle.
func welcomeInset(h, drawn int) int { return max(0, (h-drawn)/2) }

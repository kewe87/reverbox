package setup

import (
	"fmt"
	"net/http"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/emptyroom"
)

// emptyRoomFields are the empty room's switches on the Listening card: the wake word overheard, and the
// microphone muted, which is left out where software could not give it back.
func emptyRoomFields() string {
	c := config.Get().Wake
	field := func(id, name, label string, on bool) string {
		return fmt.Sprintf(`<label for="%s">%s</label>
	 <select id="%s" name="%s"><option value="on"%s>%s</option><option value="off"%s>%s</option></select>
	 `, id, label, id, name, selected(on), tr("web_on"), selected(!on), tr("web_off"))
	}
	out := field("eri", "emptyroom", tr("web_empty_room_ignore"), c.IgnoreEmptyRoom)
	if emptyroom.Get().CanMute() {
		out += field("erm", "emptymute", tr("web_empty_room_mute"), c.MuteEmptyRoom)
	}
	return out + fmt.Sprintf(`<p class="note">%s</p>`, tr("web_empty_room_note"))
}

// saveEmptyRoom takes the two switches, telling Home Assistant. A page open since before an update sends
// neither, and one that stands as it is is left alone.
func saveEmptyRoom(r *http.Request) {
	c := config.Get().Wake
	if v := r.PostFormValue("emptyroom"); (v == "on" || v == "off") && (v == "on") != c.IgnoreEmptyRoom {
		emptyroom.Get().SetIgnore(v == "on")
	}
	if v := r.PostFormValue("emptymute"); (v == "on" || v == "off") && (v == "on") != c.MuteEmptyRoom && emptyroom.Get().CanMute() {
		emptyroom.Get().SetMute(v == "on")
	}
}

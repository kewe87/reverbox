//go:build reverbox

package firstrun

import "github.com/HuskerMinion/techo5/echod/internal/lib/locale"

// The rooms offered, in the screen's language (lib/locale): a room chosen is Home Assistant's area, and
// a house that speaks German calls its kitchen Küche.
func init() {
	keys := []string{"reverbox_room_kitchen", "reverbox_room_living", "reverbox_room_bedroom", "reverbox_room_office",
		"reverbox_room_dining", "reverbox_room_bathroom", "reverbox_room_garage"}
	RoomsNow = func() []string {
		lang := LanguageNow()
		out := make([]string, 0, len(Rooms))
		for _, k := range keys {
			out = append(out, locale.Text(lang, k))
		}
		return append(out, Rooms[len(Rooms)-1]) // Other is a button, not a room
	}
}

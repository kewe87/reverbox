//go:build !reverbox

package setup

import (
	"io"
	"net/http"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/palette"
)

// Without a profile every card is drawn (component/profile.go).
func profilePage(http.ResponseWriter, string, string) {}

func profileSearched(_ string, drawn []byte) []byte { return drawn }

func profileKeywords(_ string, keys []string) []string { return keys }

func profileStyle() string { return "" }

// skinColors are a skin's own colors for the page; without a profile the page wears the theme.
func skinColors(string) (palette.Preset, bool) { return palette.Preset{}, false }

// profileLine is line, or in an edition the wording that names nothing out of sight.
func profileLine(_, line string) string { return line }

func profileBlurb(_, blurb string) string { return blurb }

// The day's limit for add-on conversations is set on the Realtime voice card (realtime.go).
func addonTalkMinutes(io.Writer, string, config.Realtime) {}

func saveAddonTalkMinutes(*http.Request) string { return "" }

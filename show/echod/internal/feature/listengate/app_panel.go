//go:build panel

package listengate

import (
	"sync/atomic"

	"github.com/HuskerMinion/techo5/echod/internal/lib/panelctl"
)

// The app says "display off" when Android has turned the tablet's display off, which the backlight
// echod asks for does not show, and "display on" again. The app is told "mic off" while the
// microphones are silenced, to let Android's microphone go, and "mic on".

var displayOff atomic.Bool

func init() { panelctl.Handle("display", appSaysDisplay) }

func appSaysDisplay(args []string) {
	if len(args) == 1 {
		displayOff.Store(args[0] == "off")
	}
}

func displayOn() bool { return !displayOff.Load() }

var send = panelctl.Send

func tellApp(deaf bool) {
	if deaf {
		send("mic off")
		return
	}
	send("mic on")
}

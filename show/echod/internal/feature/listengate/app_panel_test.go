//go:build panel

package listengate

import (
	"slices"
	"testing"
)

func TestTheAppsDisplayAndMicrophone(t *testing.T) {
	var said []string
	was := send
	send = func(line string) { said = append(said, line) }
	t.Cleanup(func() { send = was; displayOff.Store(false) })

	appSaysDisplay([]string{"off"})
	if displayOn() {
		t.Fatal("on after the app said off")
	}
	appSaysDisplay(nil)
	appSaysDisplay([]string{"on"})
	if !displayOn() {
		t.Fatal("off after the app said on")
	}
	tellApp(true)
	tellApp(false)
	if want := []string{"mic off", "mic on"}; !slices.Equal(said, want) {
		t.Fatalf("told the app %q, want %q", said, want)
	}
}

//go:build linux

package panel

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/rescue"
)

var sizes = map[string]image.Point{"show5": {960, 480}, "show8": {1280, 800}}

// states are all the screens there are.
func states() map[string]View {
	long := []string{"Example Home", "Example Guest", "A network with a very long name indeed", "Cafe", "Office", "Sixth"}
	ap := View{Net: NetOwn, OwnName: "Reverbox Rescue Mode 1234"}
	on := View{Net: NetOnline, SSID: "Example Home", Address: "192.0.2.17", OwnName: ap.OwnName}
	with := func(v View, f func(*View)) View { f(&v); return v }
	return map[string]View{
		"01-home-searching": {Net: NetSearching, OwnName: ap.OwnName, Percent: -1},
		"02-home-no-wifi":   with(ap, func(v *View) { v.Net, v.Bad = NetOff, true }),
		"03-home-own-wifi":  ap,
		"04-home-online":    on,
		"05-home-failed":    with(ap, func(v *View) { v.Bad = true }),
		"06-list":           with(ap, func(v *View) { v.Page = PageList; v.Found = long }),
		"07-list-empty":     with(ap, func(v *View) { v.Page = PageList }),
		"08-password":       with(ap, func(v *View) { v.Page = PagePassword; v.Chosen = long[2]; v.Typed = "secret12" }),
		"09-password-shown": with(ap, func(v *View) {
			v.Page, v.Chosen, v.Typed, v.Reveal, v.Shift = PagePassword, "Example Home", strings.Repeat("Ab1!", 16), true, true
		}),
		"10-password-symbols": with(ap, func(v *View) { v.Page, v.Chosen, v.Symbols = PagePassword, "Example Home", true }),
		"11-phone-own":        with(ap, func(v *View) { v.Page = PagePhone }),
		"12-phone-online":     with(on, func(v *View) { v.Page = PagePhone }),
		"13-phone-opening":    with(ap, func(v *View) { v.Page, v.Net = PagePhone, NetSearching }),
		"14-flash-ask":        with(on, func(v *View) { v.Page = PageFlash }),
		"15-install-ask":      with(on, func(v *View) { v.Page, v.Version, v.Older = PageInstall, "v2.0.0", true }),
		"16-busy-download":    with(on, func(v *View) { v.Page, v.Job, v.Percent, v.Cancelable = PageBusy, "fetch", 42, true }),
		"17-busy-install":     with(on, func(v *View) { v.Page, v.Job, v.Percent = PageBusy, "install", -1 }),
		"18-allow":            with(on, func(v *View) { v.Page = PageAllow }),
		"19-key":              with(on, func(v *View) { v.Page, v.Key = PageKey, "ab12 cd34 ef56 7890" }),
		"20-allow-held":       with(on, func(v *View) { v.Page, v.Held = PageAllow, true }),
		"21-allow-refused":    with(on, func(v *View) { v.Page, v.Bad = PageAllow, true }),
		"22-install-refused":  with(on, func(v *View) { v.Page, v.Version, v.Bad = PageInstall, "v2.0.0", true }),
		"23-download-no-wifi": with(on, func(v *View) {
			v.Page, v.Job, v.Percent, v.Cancelable, v.Lost = PageBusy, "fetch", 42, true, true
		}),
		"24-download-quiet": with(on, func(v *View) {
			v.Page, v.Job, v.Percent, v.Cancelable, v.Quiet = PageBusy, "fetch", 42, true, 3
		}),
		"25-install-long":   with(on, func(v *View) { v.Page, v.Job, v.Percent, v.Long = PageBusy, "install", -1, true }),
		"26-list-more":      with(ap, func(v *View) { v.Page, v.Found, v.Offset = PageList, long, 1 }),
		"27-home-waiting":   with(on, func(v *View) { v.Waiting = true }),
		"28-home-no-system": with(on, func(v *View) { v.NoSystem = true }),
		"29-phone-waiting":  with(ap, func(v *View) { v.Page, v.Waiting = PagePhone, true }),
	}
}

// Every screen at both sizes in both languages: what can be touched is on it, large enough for a finger, and
// does not lie over another. T5R_PICTURES keeps the pictures.
func TestScreens(t *testing.T) {
	out := os.Getenv("T5R_PICTURES")
	s := server(t)
	for board, size := range sizes {
		for name, v := range states() {
			for lang, code := range []string{"en", "de"} {
				v.Lang, v.Phase = lang, 0.5
				// The sentences as the program says them, not as a test would.
				switch name {
				case "02-home-no-wifi":
					v.Note, _ = s.Words(lang, "why_no_system")
				case "05-home-failed":
					v.Note = fmt.Sprintf(say(lang, "join_failed"), "Example Home")
				case "21-allow-refused":
					v.Note, _ = s.Words(lang, "approve_crowd")
				case "22-install-refused":
					v.Note, _ = s.Words(lang, "err_kernel")
				case "28-home-no-system":
					v.Note = say(lang, "no_start_online")
				}
				img := image.NewRGBA(image.Rectangle{Max: size})
				hits := Render(img, v)
				where := board + " " + name + " " + code
				if v.Page != PageBusy && !v.Held && len(hits) == 0 {
					t.Errorf("%s: nothing to touch", where)
				}
				for i, h := range hits {
					if !h.R.In(img.Rect) || h.R.Dy() < size.Y/12 || h.R.Dx() < size.Y/12 {
						t.Errorf("%s: %q is at %v", where, h.ID, h.R)
					}
					for _, o := range hits[:i] {
						if h.R.Overlaps(o.R) {
							t.Errorf("%s: %q lies over %q", where, h.ID, o.ID)
						}
					}
				}
				if out != "" {
					f, err := os.Create(filepath.Join(out, board+"-"+name+"-"+code+".png"))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, img)
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

// The home screen's lower left is never empty: a code to scan, or a sentence about what to do.
func TestHomeSaysWhatToDo(t *testing.T) {
	for board, size := range sizes {
		for _, n := range []Net{NetSearching, NetOnline, NetOwn, NetOff} {
			img, empty := image.NewRGBA(image.Rectangle{Max: size}), image.NewRGBA(image.Rectangle{Max: size})
			background(empty)
			Render(img, View{Net: n, OwnName: "Reverbox Rescue Mode 1234", SSID: "Example Home", Address: "192.0.2.17"})
			u := float64(size.Y) / 480
			there := 0
			for y := int(240 * u); y < int(400*u); y++ {
				for x := int(24 * u); x < int(200*u); x++ {
					if img.RGBAAt(x, y) != empty.RGBAAt(x, y) {
						there++
					}
				}
			}
			if there < 200 {
				t.Errorf("%s, net %d: the lower left has %d pixels", board, n, there)
			}
		}
	}
}

// Nothing is inside the ring.
func TestRingIsEmpty(t *testing.T) {
	for _, phase := range []float64{0, 0.25, 0.5, 0.75} {
		img, empty := image.NewRGBA(image.Rect(0, 0, 960, 480)), image.NewRGBA(image.Rect(0, 0, 960, 480))
		background(empty)
		Render(img, View{Page: PageBusy, Job: "fetch", Percent: -1, Phase: phase})
		for x := -24; x <= 24; x += 3 { // the glow reaches a little inward; the middle stays empty
			for y := -24; y <= 24; y += 3 {
				if c := img.RGBAAt(480+x, 168+y); c != empty.RGBAAt(480+x, 168+y) {
					t.Fatalf("phase %v: something at %d,%d in the ring: %v", phase, x, y, c)
				}
			}
		}
	}
}

func TestKeysCoverAPassword(t *testing.T) {
	for _, lang := range []int{English, German} {
		have := " " + strings.Join(append(append(Keys(lang, false, false), Keys(lang, false, true)...), Keys(lang, true, false)...), "")
		for c := rune(32); c < 127; c++ {
			if !strings.ContainsRune(have, c) {
				t.Errorf("language %d: %q cannot be typed", lang, c)
			}
		}
	}
}

type backend struct {
	o                  rescue.Overview
	waiting            int
	key                string
	joins              []rescue.Network
	did                []string
	pressed            []time.Duration
	refuse, restartErr error
	shut               bool // "allow" lets nobody in
	noteText           string
	noteBad            bool
	sentences          map[string]string
}

func (b *backend) State() rescue.Overview  { return b.o }
func (b *backend) Note(int) (string, bool) { return b.noteText, b.noteBad }

// Words stands for the rescue system's, which the real one (a *rescue.Server) is asked in messages_test.go.
func (b *backend) Words(lang int, key string) (string, bool) {
	text, ok := b.sentences[key]
	return text, ok
}
func (b *backend) Join(n rescue.Network) error {
	b.joins = append(b.joins, n)
	return b.refuse
}
func (b *backend) Renew(kind string) error { b.did = append(b.did, "renew "+kind); return nil }
func (b *backend) Install(s string) error {
	b.did = append(b.did, "install "+s)
	return b.refuse
}
func (b *backend) Discard() error     { b.did = append(b.did, "discard"); return nil }
func (b *backend) Cancel() error      { b.did = append(b.did, "cancel"); return nil }
func (b *backend) Restart() error     { b.did = append(b.did, "restart"); return b.restartErr }
func (b *backend) Waiting() int       { return b.waiting }
func (b *backend) WaitingKey() string { return b.key }
func (b *backend) Approved() bool     { return false }
func (b *backend) Press(d time.Duration) bool {
	b.pressed = append(b.pressed, d)
	return !b.shut
}
func (b *backend) OwnName() string { return "Reverbox Rescue Mode 1234" }
func (b *backend) OpenAP()         { b.did = append(b.did, "ap") }
func (b *backend) SetScreenLanguage(lang int) {
	b.did = append(b.did, fmt.Sprintf("language %d", lang))
}

// wait moves a UI's clock past the time a page takes no touch; the first call gives it a clock of its own.
func wait(ui *UI) {
	if ui.now == nil {
		at := time.Now()
		ui.now = func() time.Time { return at }
	}
	ui.View() // whatever has come up by now, has
	at := ui.now().Add(settle + time.Millisecond)
	ui.now = func() time.Time { return at }
}

// touch touches the middle of what is drawn for id, once the page takes touches.
func touch(t *testing.T, ui *UI, id string) {
	t.Helper()
	wait(ui)
	img := image.NewRGBA(image.Rect(0, 0, 960, 480))
	hits := Render(img, ui.View())
	for _, h := range hits {
		if h.ID == id {
			ui.Touch(Touch{At: h.R.Min.Add(h.R.Max).Div(2), Down: ui.clock()}, hits)
			return
		}
	}
	t.Fatalf("there is no %q on page %d", id, ui.View().Page)
}

func TestTypingAWifiPassword(t *testing.T) {
	b := &backend{}
	b.o.Net = rescue.NetStatus{State: rescue.NetNone, Found: []rescue.Found{{SSID: "Example Home"}, {SSID: "Open", Open: true}}}
	ui := &UI{B: b}
	touch(t, ui, "wifi")
	touch(t, ui, "net:0")
	for _, id := range []string{"key:a", "shift", "key:B", "key:c", "del", "sym", "key:!", "sym", "key: ", "key:1", "key:2", "key:3", "key:4", "key:5", "join"} {
		touch(t, ui, id)
	}
	want := rescue.Network{SSID: "Example Home", Password: "aB! 12345"}
	if len(b.joins) != 1 || b.joins[0] != want {
		t.Fatalf("joined %q", b.joins)
	}
	if ui.View().Page != PageHome || ui.typed != "" {
		t.Error("the password stayed on the screen")
	}
	// A refusal stays on the keyboard and says why.
	b.refuse = &rescue.Refused{Why: "err_wifi"}
	touch(t, ui, "wifi")
	touch(t, ui, "net:0")
	for range 8 {
		touch(t, ui, "key:a")
	}
	touch(t, ui, "join")
	if v := ui.View(); v.Page != PagePassword || !v.Bad || v.Note == "" {
		t.Errorf("page %d, note %q", v.Page, v.Note)
	}
	b.refuse, b.joins = nil, nil
	touch(t, ui, "back")
	touch(t, ui, "net:1")
	if len(b.joins) != 1 || b.joins[0] != (rescue.Network{SSID: "Open"}) {
		t.Errorf("an open network: %q", b.joins)
	}
}

// Nothing is installed by one touch.
func TestReinstallAsksFirst(t *testing.T) {
	b := &backend{}
	b.o.Net.State = rescue.NetHome
	ui := &UI{B: b}
	touch(t, ui, "flash")
	if len(b.did) != 0 {
		t.Fatalf("done at the first touch: %v", b.did)
	}
	touch(t, ui, "no")
	touch(t, ui, "flash")
	touch(t, ui, "yes")
	if strings.Join(b.did, ",") != "renew system" {
		t.Errorf("did %v", b.did)
	}
	b.o.Staged = &rescue.Firmware{Version: "v1", Sum: "abc", Older: true}
	touch(t, ui, "install")
	if b.did[len(b.did)-1] != "install abc" {
		t.Errorf("did %v", b.did)
	}
}

// Off the network the firmware button does nothing, and the phone button opens the device's own network.
func TestWithoutNetwork(t *testing.T) {
	b := &backend{}
	b.o.Net.State = rescue.NetNone
	ui := &UI{B: b}
	for _, h := range Render(image.NewRGBA(image.Rect(0, 0, 960, 480)), ui.View()) {
		if h.ID == "flash" {
			t.Error("reinstall can be touched without a network")
		}
	}
	touch(t, ui, "phone")
	if strings.Join(b.did, ",") != "ap" {
		t.Errorf("did %v", b.did)
	}
}

// The question answers for what was waiting when it came up.
func TestAllowOnTheScreen(t *testing.T) {
	b := &backend{waiting: 1}
	ui := &UI{B: b}
	if ui.View().Page != PageAllow {
		t.Fatal("no question")
	}
	touch(t, ui, "allow")
	if len(b.pressed) != 1 || b.pressed[0] < settle { // since the question came up
		t.Errorf("pressed %v", b.pressed)
	}
	touch(t, ui, "later")
	if ui.View().Page != PageHome || len(b.pressed) != 1 {
		t.Error("not now")
	}
	b.waiting = 0
	ui.View()
	b.waiting = 1
	if ui.View().Page != PageAllow {
		t.Error("the next one is not asked about")
	}
}

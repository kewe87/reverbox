//go:build linux

package panel

import (
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/rescue"
)

// drawn draws v on a Show 5's screen and keeps what was written and how the buttons were marked.
func drawn(v View) (*canvas, []Hit, *image.RGBA) {
	img := image.NewRGBA(image.Rect(0, 0, 960, 480))
	c := newCanvas(img, v.Lang)
	c.kinds = map[string]kind{}
	return c, c.show(v), img
}

func (c *canvas) all() string { return strings.Join(c.said, " ") }

func rect(hits []Hit, id string) (image.Rectangle, bool) {
	for _, h := range hits {
		if h.ID == id {
			return h.R, true
		}
	}
	return image.Rectangle{}, false
}

// aim is where id stands on the page as it is once it takes touches.
func aim(t *testing.T, ui *UI, id string) (image.Point, []Hit) {
	t.Helper()
	v := ui.View()
	v.Held = false
	_, hits, _ := drawn(v)
	r, ok := rect(hits, id)
	if !ok {
		t.Fatalf("there is no %q on page %d", id, v.Page)
	}
	return r.Min.Add(r.Max).Div(2), hits
}

// Finding 1. A question or a job that comes up by itself takes no touch for a moment, and none from a finger
// that was down before then, however late it lifts.
func TestAPageThatCameUpByItselfWaits(t *testing.T) {
	for _, c := range []struct {
		name, id, done string
		up             func(b *backend)
	}{
		{"allow", "allow", "press", func(b *backend) { b.waiting = 1 }},
		{"key", "allow", "press", func(b *backend) { b.key = "AB12 CD34" }},
		{"install", "install", "install abc", func(b *backend) { b.o.Staged = &rescue.Firmware{Version: "v1", Sum: "abc"} }},
		{"busy", "cancel", "cancel", func(b *backend) { b.o.Job, b.o.Cancelable = "fetch", true }},
	} {
		b := &backend{}
		b.o.Net.State = rescue.NetHome
		ui := &UI{B: b}
		now := time.Unix(1000, 0)
		ui.now = func() time.Time { return now }
		ui.View()
		c.up(b)
		came := now
		if v := ui.View(); !v.Held {
			t.Fatalf("%s: shown as ready at once", c.name)
		}
		_, held, _ := drawn(ui.View())
		if _, ok := rect(held, c.id); ok {
			t.Errorf("%s: can be touched at once", c.name)
		}
		at, hits := aim(t, ui, c.id)
		done := func() string {
			if len(b.pressed) > 0 {
				return "press"
			}
			return strings.Join(b.did, ",")
		}
		for _, early := range []struct {
			what  string
			down  time.Duration // from when the page came up
			taken time.Duration // when the tap arrives
		}{
			{"at once", 100 * time.Millisecond, 200 * time.Millisecond},
			{"down before the page came up", -200 * time.Millisecond, 2 * time.Second},
			{"down while it was held, lifted late", time.Second, 3 * time.Second},
		} {
			now = came.Add(early.taken)
			ui.Touch(Touch{At: at, Down: came.Add(early.down)}, hits)
			if got := done(); got != "" {
				t.Fatalf("%s, %s: done %q", c.name, early.what, got)
			}
		}
		now = came.Add(settle + 100*time.Millisecond)
		ui.Touch(Touch{At: at, Down: now}, hits)
		if got := done(); got != c.done {
			t.Errorf("%s: after the wait %q, want %q", c.name, got, c.done)
		}
	}
}

// Finding 1. The page under it waits as well once it has gone: a second tap on "not now" or "allow" would land
// on what is there then. And a question about other firmware is a new question.
func TestThePageUnderneathWaitsToo(t *testing.T) {
	b := &backend{waiting: 1}
	b.o.Net.State = rescue.NetHome
	ui := &UI{B: b}
	touch(t, ui, "later")
	_, hits, _ := drawn(ui.View())
	r, ok := rect(hits, "restart")
	if !ok {
		t.Fatal("not the home page")
	}
	ui.Touch(Touch{At: r.Min.Add(r.Max).Div(2), Down: ui.clock()}, hits)
	if len(b.did) != 0 {
		t.Fatalf("done at once: %v", b.did)
	}
	touch(t, ui, "restart")
	if strings.Join(b.did, ",") != "restart" {
		t.Errorf("did %v", b.did)
	}

	b = &backend{}
	b.o.Staged = &rescue.Firmware{Version: "v1", Sum: "first"}
	ui = &UI{B: b}
	wait(ui)
	at, hits := aim(t, ui, "install")
	b.o.Staged = &rescue.Firmware{Version: "v2", Sum: "second"}
	ui.View()
	ui.Touch(Touch{At: at, Down: ui.clock()}, hits)
	if len(b.did) != 0 {
		t.Errorf("other firmware was installed at once: %v", b.did)
	}
}

// Finding 2. What was not done is said on the question.
func TestAQuestionSaysWhyNothingHappened(t *testing.T) {
	said := func(ui *UI, want string) {
		t.Helper()
		v := ui.View()
		c, _, _ := drawn(v)
		if !v.Bad || v.Note != want || !strings.Contains(c.all(), strings.Fields(want)[0]) {
			t.Errorf("page %d: note %q, want %q on the screen", v.Page, v.Note, want)
		}
	}
	b := &backend{waiting: 2, shut: true, sentences: map[string]string{"approve_crowd": "Crowded here."}}
	ui := &UI{B: b}
	touch(t, ui, "allow")
	if ui.View().Page != PageAllow {
		t.Fatal("the question went")
	}
	said(ui, "Crowded here.")

	b = &backend{waiting: 1, shut: true}
	ui = &UI{B: b}
	touch(t, ui, "allow")
	said(ui, words["allow_failed"][English])

	b = &backend{key: "AB12", shut: true}
	ui = &UI{B: b}
	touch(t, ui, "allow")
	said(ui, words["allow_failed_key"][English])

	b = &backend{refuse: &rescue.Refused{Why: "err_gone"}}
	b.o.Staged = &rescue.Firmware{Version: "v1", Sum: "abc"}
	ui = &UI{B: b}
	touch(t, ui, "install")
	said(ui, words["refused_err_gone"][English])

	// Taken on, and then it failed: the job's note, on the question that is back.
	b = &backend{noteText: "Another kernel.", noteBad: true}
	b.o.Staged = &rescue.Firmware{Version: "v1", Sum: "abc"}
	said(&UI{B: b}, "Another kernel.")
}

// Finding 3. A question that was put off can be taken up again, from the home page and the phone page.
func TestAPutOffQuestionHasAWayBack(t *testing.T) {
	for _, from := range []string{"home", "phone"} {
		b := &backend{waiting: 1}
		ui := &UI{B: b}
		touch(t, ui, "later")
		if from == "phone" {
			touch(t, ui, "phone")
		}
		touch(t, ui, "waiting")
		if ui.View().Page != PageAllow {
			t.Errorf("%s: page %d", from, ui.View().Page)
		}
		b.waiting = 0
		ui.View()
		if _, hits, _ := drawn(ui.View()); func() bool { _, ok := rect(hits, "waiting"); return ok }() {
			t.Errorf("%s: a button for nobody", from)
		}
	}
}

// Finding 4. Without its own network open, nothing names it: a phone would look for it in vain.
func TestAClosedNetworkIsNotNamed(t *testing.T) {
	const name = "Reverbox Rescue Mode 1234"
	for lang := range 2 {
		for _, n := range []Net{NetSearching, NetOff} {
			c, _, _ := drawn(View{Lang: lang, Net: n, OwnName: name})
			if all := c.all(); strings.Contains(all, "1234") || strings.Contains(all, strings.ToUpper(words["own_wifi"][lang])) || strings.Contains(all, words["own_wifi"][lang]) {
				t.Errorf("net %d, language %d: %q", n, lang, all)
			}
			if !strings.Contains(c.all(), strings.Trim(words["phone"][lang], " ")) && !strings.Contains(c.all(), "„"+words["phone"][lang]) {
				t.Errorf("net %d, language %d: nothing says how to open it", n, lang)
			}
		}
		c, _, _ := drawn(View{Lang: lang, Net: NetOwn, OwnName: name})
		if !strings.Contains(c.all(), "1234") {
			t.Errorf("language %d: the open network has no name: %q", lang, c.all())
		}
	}
}

// Finding 5. Every network found can be chosen.
func TestEveryNetworkCanBeChosen(t *testing.T) {
	b := &backend{}
	b.o.Net.State = rescue.NetNone
	for _, n := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven"} {
		b.o.Net.Found = append(b.o.Net.Found, rescue.Found{SSID: n})
	}
	ui := &UI{B: b}
	touch(t, ui, "wifi")
	touch(t, ui, "more")
	touch(t, ui, "more")
	touch(t, ui, "net:10")
	if v := ui.View(); v.Page != PagePassword || v.Chosen != "eleven" {
		t.Fatalf("page %d, chosen %q", v.Page, v.Chosen)
	}
	touch(t, ui, "back")
	touch(t, ui, "more") // from the last part round to the first
	touch(t, ui, "net:0")
	if ui.View().Chosen != "one" {
		t.Errorf("chosen %q", ui.View().Chosen)
	}
}

// Finding 6. With nothing to start, the firmware is marked as what to do and a touch on "start normally" says
// why nothing restarts.
func TestNothingToStart(t *testing.T) {
	good := []rescue.Slot{{Name: "a", There: true, State: "good"}}
	b := &backend{restartErr: errors.New("rescue: a normal start is not possible")}
	b.o.Net.State = rescue.NetHome
	ui := &UI{B: b}
	c, _, _ := drawn(ui.View())
	if c.kinds["Reinstall firmware"] != main || c.kinds["Restart normally"] != plain {
		t.Errorf("nothing to start: flash %d, restart %d", c.kinds["Reinstall firmware"], c.kinds["Restart normally"])
	}
	touch(t, ui, "restart")
	if v := ui.View(); v.Note != words["no_start_online"][English] || !v.Bad {
		t.Errorf("note %q", v.Note)
	}
	b.o.Net.State = rescue.NetNone
	touch(t, ui, "restart")
	if v := ui.View(); v.Note != words["no_start_offline"][English] {
		t.Errorf("offline: note %q", v.Note)
	}
	b.o.Net.State, b.o.Slots = rescue.NetHome, good
	c, _, _ = drawn(ui.View())
	if c.kinds["Reinstall firmware"] != warn || c.kinds["Restart normally"] != main {
		t.Errorf("with a system: flash %d, restart %d", c.kinds["Reinstall firmware"], c.kinds["Restart normally"])
	}

	// The rescue system's own restart leaves a note even where the screen adds nothing.
	s := server(t)
	if err := s.Restart(); err == nil {
		t.Fatal("restarted with no store")
	}
	if text, bad := s.Note(German); !bad || text == "" {
		t.Errorf("note %q", text)
	}
}

// Findings 7 and 8. "Not now" is the way to go on both questions about letting somebody in, and both say what
// allowing does and what to do when in doubt.
func TestNotNowIsTheWayToGo(t *testing.T) {
	for _, c := range []struct {
		page Page
		want [2][]string
	}{
		{PageAllow, [2][]string{{"only if that is you", "Not sure", "Not now"}, {"nur, wenn du das selbst bist", "Im Zweifel", "Jetzt nicht"}}},
		{PageKey, [2][]string{{"replaces your key", "stranger", "same code", "Not now"}, {"ersetzt deinen", "fremde", "denselben Code", "Jetzt nicht"}}},
	} {
		for lang := range 2 {
			d, _, _ := drawn(View{Lang: lang, Page: c.page, Key: "AB12 CD34"})
			if d.kinds[words["not_now"][lang]] != main || d.kinds[words["allow"][lang]] != warn {
				t.Errorf("page %d, language %d: not now %d, allow %d", c.page, lang, d.kinds[words["not_now"][lang]], d.kinds[words["allow"][lang]])
			}
			for _, part := range c.want[lang] {
				if !strings.Contains(d.all(), part) {
					t.Errorf("page %d, language %d: %q is not said: %q", c.page, lang, part, d.all())
				}
			}
		}
	}
}

// Finding 9. A download can be cancelled and says when the Wi-Fi is gone or nothing arrives; what writes says to
// leave the device plugged in and offers no way to stop it.
func TestWhatRunsSaysHowItStands(t *testing.T) {
	b := &backend{}
	b.o.Net.State, b.o.Job, b.o.Cancelable = rescue.NetHome, "fetch", true
	ui := &UI{B: b}
	screen := func() string {
		c, _, _ := drawn(ui.View())
		return c.all()
	}
	check := func(what, want string) {
		t.Helper()
		if got := screen(); !strings.Contains(got, strings.Join(strings.Fields(want)[:4], " ")) {
			t.Errorf("%s: %q", what, got)
		}
	}
	check("downloading", words["safe_to_cancel"][English])
	b.o.Net.Lost = true
	check("the network lost", words["lost"][English])
	b.o.Net.Lost, b.o.Net.State = false, rescue.NetSearch
	check("no network", words["lost"][English])
	b.o.Net.State, b.o.Quiet = rescue.NetHome, 3*time.Minute+time.Second
	check("nothing arriving", "Nothing has arrived for 3 min.")
	touch(t, ui, "cancel")
	if strings.Join(b.did, ",") != "cancel" {
		t.Errorf("did %v", b.did)
	}

	b.o = rescue.Overview{Job: "install", Percent: -1}
	ui = &UI{B: b}
	check("installing", words["keep_plugged"][English])
	wait(ui)
	if _, hits, _ := drawn(ui.View()); len(hits) != 0 {
		t.Errorf("installing can be touched: %v", hits)
	}
	b.o.Running = long
	check("installing for too long", words["long"][English])
}

// Finding 10. There is nothing to connect with before a password has eight characters.
func TestConnectNeedsAPassword(t *testing.T) {
	for n := range 10 {
		_, hits, _ := drawn(View{Page: PagePassword, Chosen: "Example Home", Typed: strings.Repeat("x", n)})
		if _, ok := rect(hits, "join"); ok != (n >= 8) {
			t.Errorf("%d characters: connect %v", n, ok)
		}
	}
}

// Finding 11. An open network says that it is being joined, until it is or it has failed.
func TestAnOpenNetworkSaysItIsConnecting(t *testing.T) {
	for _, failed := range []bool{false, true} {
		b := &backend{}
		b.o.Net = rescue.NetStatus{State: rescue.NetNone, Found: []rescue.Found{{SSID: "Open", Open: true}}}
		ui := &UI{B: b}
		touch(t, ui, "wifi")
		touch(t, ui, "net:0")
		if v := ui.View(); v.Page != PageHome || v.Note != words["joining"][English] || v.Bad {
			t.Fatalf("page %d, note %q", v.Page, v.Note)
		}
		touch(t, ui, "lang")
		if v := ui.View(); v.Note != words["joining"][German] {
			t.Errorf("after another touch: %q", v.Note)
		}
		if failed {
			b.o.Net.Failed = "Open"
			if v := ui.View(); !v.Bad || !strings.Contains(v.Note, "Open") || strings.Contains(v.Note, "…") {
				t.Errorf("failed: %q", v.Note)
			}
		} else {
			b.o.Net = rescue.NetStatus{State: rescue.NetHome, SSID: "Open", Given: true}
			if v := ui.View(); v.Note != "" {
				t.Errorf("joined: %q", v.Note)
			}
		}
	}
}

// Finding 12. The password page is headed by its network; what went wrong has a line of its own, is only that
// network's, and shows that it was cut.
func TestAnOldFailureStaysOffAnotherNetwork(t *testing.T) {
	b := &backend{noteText: "Something older.", noteBad: true}
	b.o.Net = rescue.NetStatus{State: rescue.NetNone, Failed: "Other", Found: []rescue.Found{{SSID: "Example Home"}, {SSID: "Other"}}}
	ui := &UI{B: b}
	touch(t, ui, "wifi")
	touch(t, ui, "net:0")
	v := ui.View()
	c, _, _ := drawn(v)
	if v.Note != "" || !strings.Contains(c.all(), "Example Home") {
		t.Errorf("note %q on %q", v.Note, c.all())
	}
	touch(t, ui, "back")
	touch(t, ui, "net:1")
	v = ui.View()
	c, _, _ = drawn(v)
	if !v.Bad || !strings.Contains(v.Note, "Other") || !strings.Contains(c.all(), strings.ToUpper(words["password_for"][English])) && !strings.Contains(c.all(), words["password_for"][English]) {
		t.Errorf("note %q on %q", v.Note, c.all())
	}
	long := strings.Repeat("very long words here ", 12)
	v.Note, v.Lang = long, German
	c, _, _ = drawn(v)
	var line string
	for _, s := range c.said {
		if strings.HasPrefix(s, "very long") {
			line = s
		}
	}
	if !strings.HasSuffix(line, "…") || c.width(lookBody, noteSize, line) > c.w-2*passMargin {
		t.Errorf("cut as %q, %v wide", line, c.width(lookBody, noteSize, line))
	}
}

// Findings 13 to 20: the sizes and edges on the Show 5.
func TestSizesAndEdges(t *testing.T) {
	for name, v := range states() {
		for lang := range 2 {
			v.Lang, v.Held = lang, false
			if v.Page == PagePassword && len(v.Typed) < 8 {
				v.Typed = "password" // so that "connect" can be touched, and its edge measured
			}
			c, hits, _ := drawn(v)
			if c.least < smallest { // 19
				t.Errorf("%s: writing of size %v", name, c.least)
			}
			left, right := 960, 0
			for _, h := range hits {
				left, right = min(left, h.R.Min.X), max(right, h.R.Max.X)
				switch h.ID {
				case "back", "lang", "waiting", "more", "reveal": // 13
					if h.R.Dy() < int(touchable) {
						t.Errorf("%s: %q is %d high", name, h.ID, h.R.Dy())
					}
				}
				if v.Symbols && strings.HasPrefix(h.ID, "key:") && h.ID != "key: " && h.R.Dx() < 70 { // 14
					t.Errorf("%s: %q is %d wide", name, h.ID, h.R.Dx())
				}
			}
			if v.Page == PagePassword { // 15
				rows := map[int][2]int{}
				for _, h := range hits {
					r, ok := rows[h.R.Min.Y]
					if !ok {
						r = [2]int{960, 0}
					}
					rows[h.R.Min.Y] = [2]int{min(r[0], h.R.Min.X), max(r[1], h.R.Max.X)}
				}
				for y, r := range rows {
					edge := [2]int{int(passMargin), 960 - int(passMargin)}
					if y == 48 { // the field stands left of its button
						edge[0] = r[0]
					}
					if r != edge {
						t.Errorf("%s: the row at %d reaches from %d to %d", name, y, r[0], r[1])
					}
				}
			}
		}
	}
}

// Findings 19 and 22 together: the larger small writing and the longer word still stay inside their buttons, on
// the narrower columns of a Show 8 too.
func TestWritingStaysInItsButton(t *testing.T) {
	for _, size := range []image.Point{{960, 480}, {1280, 800}} {
		for lang := range 2 {
			for _, n := range []Net{NetOff, NetOnline} {
				img := image.NewRGBA(image.Rectangle{Max: size})
				hits := Render(img, View{Lang: lang, Net: n, SSID: "Example Home", Address: "192.0.2.17"})
				r, ok := rect(hits, "wifi")
				if !ok {
					t.Fatal("no button for the Wi-Fi")
				}
				for y := r.Max.Y - 10; y < r.Max.Y-6; y++ {
					for x := r.Min.X + 12; x < r.Max.X-12; x++ {
						if c := img.RGBAAt(x, y); max(c.R, c.G, c.B) > 80 {
							t.Fatalf("%v, language %d, net %d: writing at %d,%d, at the button's foot %v", size, lang, n, x, y, r)
						}
					}
				}
			}
		}
	}
}

// Finding 16: the code's white square stands on the column's edge, as the writing over it does.
func TestTheCodeStandsOnTheEdge(t *testing.T) {
	_, _, img := drawn(View{Net: NetOnline, SSID: "Example Home", Address: "192.0.2.17"})
	white := func(x int) bool {
		for y := 230; y < 390; y++ {
			if (img.RGBAAt(x, y) == color.RGBA{0xff, 0xff, 0xff, 0xff}) {
				return true
			}
		}
		return false
	}
	if !white(24) || white(23) {
		t.Errorf("white at 24: %v, at 23: %v", white(24), white(23))
	}
}

// Finding 17: the device's network name is one line, or breaks before its number.
func TestTheNameStaysWhole(t *testing.T) {
	for _, w := range []float64{254, 200, 150} {
		c := newCanvas(image.NewRGBA(image.Rect(0, 0, 960, 480)), English)
		lines, size := c.nameLines(lookStrong, 19, w, "Reverbox Rescue Mode 1234")
		if size < smallest || len(lines) > 1 && lines[len(lines)-1] != "1234" {
			t.Errorf("%v wide: %q at %v", w, lines, size)
		}
	}
}

// Finding 20: the lines around buttons, keys and list rows can be seen: 3 to 1 against the background.
func TestLinesCanBeSeen(t *testing.T) {
	light := func(c color.RGBA) float64 {
		part := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B)
	}
	_, hits, img := drawn(View{Page: PagePhone, Net: NetOwn, OwnName: "Reverbox Rescue Mode 1234"})
	list, rows, rowImg := drawn(View{Page: PageList, Found: []string{"Example Home"}})
	_ = list
	for _, c := range []struct {
		img  *image.RGBA
		hits []Hit
		id   string
	}{{img, hits, "back"}, {rowImg, rows, "net:0"}, {rowImg, rows, "phone"}} {
		r, ok := rect(c.hits, c.id)
		if !ok {
			t.Fatalf("there is no %q", c.id)
		}
		line, back := c.img.RGBAAt(r.Min.X, r.Min.Y+r.Dy()/2), c.img.RGBAAt(r.Min.X-3, r.Min.Y+r.Dy()/2)
		if ratio := (light(line) + 0.05) / (light(back) + 0.05); ratio < 3 {
			t.Errorf("%q: %.1f to 1", c.id, ratio)
		}
	}
}

// Findings 21 and 22: the words.
func TestTheWords(t *testing.T) {
	for lang, want := range [][]string{{"Discard", "plugged in"}, {"Verwerfen", "eingesteckt lassen"}} {
		c, _, _ := drawn(View{Lang: lang, Page: PageInstall, Version: "v2"})
		for _, part := range want {
			if !strings.Contains(c.all(), part) && !strings.Contains(c.all(), strings.ToUpper(part)) {
				t.Errorf("language %d: %q is not said: %q", lang, part, c.all())
			}
		}
	}
	if words["wifi"][German] != "WLAN einrichten" {
		t.Errorf("wifi: %q", words["wifi"][German])
	}
	if text, _ := server(t).Words(German, "why_no_system"); !strings.Contains(text, words["flash"][German]) {
		t.Errorf("no system, and no next step: %q", text)
	}
}

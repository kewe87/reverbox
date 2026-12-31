//go:build linux

package panel

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/rescue"
)

// Backend is what the screen asks of the rescue system: a *rescue.Server.
type Backend interface {
	State() rescue.Overview
	Note(lang int) (string, bool)
	Words(lang int, key string) (string, bool)
	Join(rescue.Network) error
	Renew(kind string) error
	Install(sum string) error
	Discard() error
	Cancel() error
	Restart() error
	Waiting() int
	WaitingKey() string
	Approved() bool
	Press(held time.Duration) bool
	OwnName() string
	OpenAP()
	SetScreenLanguage(lang int)
}

// settle is how long a question or a job that came up by itself takes no touch, and the page under it once it
// has gone: a finger that was on its way to something else lands on what is there now.
const settle = 1500 * time.Millisecond

// long is how long an installation runs before the screen says what to do when it does not end.
const long = 15 * time.Minute

// Touch is a tap: where it was, and when the finger came down.
type Touch struct {
	At   image.Point
	Down time.Time
}

// UI is the screen's state: which page, and what was typed.
type UI struct {
	B    Backend
	Lang int

	page    Page
	chosen  string
	typed   string
	reveal  bool
	shift   bool
	symbols bool
	offset  int    // which part of the list of networks is shown
	message string // a refusal of what was touched
	bad     bool
	joining string // the network asked for, until it is known how that went
	later   bool   // "not now" was said, until nobody waits any more
	found   []rescue.Found

	over  string    // the question or job that lies over the page, "" for none
	since time.Time // when it came up
	until time.Time // a touch that began before this is not taken
	sum   string    // of the firmware the question to install is about

	now func() time.Time // the tests' clock
}

func (ui *UI) clock() time.Time {
	if ui.now != nil {
		return ui.now()
	}
	return time.Now()
}

// maxTyped is the longest a password gets (a 64 digit key).
const maxTyped = 64

// View is what is to be drawn now.
func (ui *UI) View() View {
	o := ui.B.State()
	v := View{
		Lang: ui.Lang, Page: ui.page, OwnName: ui.B.OwnName(), SSID: o.Net.SSID, Address: o.Net.Address,
		Chosen: ui.chosen, Typed: ui.typed, Reveal: ui.reveal, Shift: ui.shift, Symbols: ui.symbols,
		Job: o.Job, Percent: o.Percent, Key: ui.B.WaitingKey(), NoSystem: !startable(o),
	}
	switch o.Net.State {
	case rescue.NetHome:
		v.Net = NetOnline
	case rescue.NetAP:
		v.Net = NetOwn
	case rescue.NetNone:
		v.Net = NetOff
	default:
		v.Net = NetSearching
	}
	// The list stays as it was while the search starts over, or it would empty itself under a finger.
	if len(o.Net.Found) > 0 {
		ui.found = o.Net.Found
	}
	for _, f := range ui.found {
		v.Found = append(v.Found, f.SSID)
	}
	if pages := listPages(len(v.Found)); ui.offset >= pages {
		ui.offset = 0
	}
	v.Offset = ui.offset

	// What cannot wait goes over the page that is open.
	over := ""
	switch {
	case o.Job != "":
		v.Page, over = PageBusy, "busy "+o.Job
	case v.Key != "" && !ui.later:
		v.Page, over = PageKey, "key "+v.Key
	case ui.B.Waiting() > 0 && !ui.B.Approved() && !ui.later:
		v.Page, over = PageAllow, "allow"
	case o.Staged != nil:
		v.Page, v.Version, v.Older = PageInstall, o.Staged.Version, o.Staged.Older
		ui.sum, over = o.Staged.Sum, "install "+o.Staged.Sum
	}
	now := ui.clock()
	if over != ui.over {
		ui.over, ui.since, ui.until = over, now, now.Add(settle)
		ui.message, ui.bad = "", false
	}
	v.Held = over != "" && now.Before(ui.until)
	if ui.B.Waiting() == 0 && v.Key == "" {
		ui.later = false
	}
	v.Waiting = ui.later && (v.Key != "" || ui.B.Waiting() > 0 && !ui.B.Approved())

	if o.Job != "" {
		v.Cancelable, v.Quiet = o.Cancelable, int(o.Quiet/time.Minute)
		v.Lost = o.Cancelable && (o.Net.State != rescue.NetHome || o.Net.Lost)
		v.Long = o.Job == "install" && o.Running >= long
	}

	switch ui.joining {
	case "":
	case o.Net.Failed: // said below
		ui.joining = ""
	default:
		if o.Net.State == rescue.NetHome && o.Net.SSID == ui.joining && o.Net.Given {
			ui.joining = ""
		}
	}
	v.Note, v.Bad = ui.note(v.Page, o)
	return v
}

// note is the sentence a page shows below what can be touched.
func (ui *UI) note(page Page, o rescue.Overview) (string, bool) {
	if ui.message != "" {
		return ui.message, ui.bad
	}
	failed := func() string { return fmt.Sprintf(say(ui.Lang, "join_failed"), o.Net.Failed) }
	switch page {
	case PageAllow, PageKey, PageFlash:
		return "", false
	case PageInstall: // why it was not installed, when it was tried
		if text, bad := ui.B.Note(ui.Lang); bad {
			return text, true
		}
		return "", false
	case PagePassword: // only what went wrong with this network
		if o.Net.Failed != "" && o.Net.Failed == ui.chosen {
			return failed(), true
		}
		return "", false
	}
	if ui.joining != "" {
		return say(ui.Lang, "joining"), false
	}
	text, bad := ui.B.Note(ui.Lang)
	if o.Net.Failed != "" && !bad {
		return failed(), true
	}
	return text, bad
}

// startable is whether "start normally" would leave this system.
func startable(o rescue.Overview) bool { return o.StoreErr == nil && rescue.Startable(o.Slots) }

// Touch does what was touched, on the screen as hits has it. A finger that came down before the page had
// settled is not taken.
func (ui *UI) Touch(t Touch, hits []Hit) {
	if t.Down.Before(ui.until) {
		return
	}
	for _, h := range hits {
		if t.At.In(h.R) {
			ui.do(h.ID)
			return
		}
	}
}

func (ui *UI) do(id string) {
	o := ui.B.State()
	ui.message, ui.bad = "", false
	var err error
	switch {
	case id == "lang":
		ui.Lang = 1 - ui.Lang
		ui.B.SetScreenLanguage(ui.Lang)
	case id == "back":
		if ui.page == PagePassword {
			ui.page, ui.typed = PageList, ""
		} else {
			ui.page = PageHome
		}
	case id == "wifi":
		ui.page, ui.offset = PageList, 0
	case id == "more":
		ui.offset = (ui.offset + 1) % listPages(len(ui.found))
	case id == "phone":
		ui.page = PagePhone
		if o.Net.State != rescue.NetHome {
			ui.B.OpenAP()
		}
	case id == "flash":
		ui.page = PageFlash
	case id == "no":
		ui.page = PageHome
	case id == "yes":
		ui.page = PageHome
		err = ui.B.Renew(rescue.KindSystem)
	case id == "install":
		if ui.sum != "" { // the one that was shown
			err = ui.B.Install(ui.sum)
		}
	case id == "discard":
		err = ui.B.Discard()
	case id == "cancel":
		err = ui.B.Cancel()
	case id == "restart":
		err = ui.B.Restart()
		var no *rescue.Refused
		if err != nil && !errors.As(err, &no) && !startable(o) {
			key := "no_start_offline"
			if o.Net.State == rescue.NetHome {
				key = "no_start_online"
			}
			ui.message, ui.bad = say(ui.Lang, key), true
		}
	case id == "allow":
		// Only what was waiting when the question came up: the tap answers that one.
		if !ui.since.IsZero() && !ui.B.Press(ui.clock().Sub(ui.since)) {
			ui.notAllowed()
		}
	case id == "later":
		ui.later = true
	case id == "waiting":
		ui.later = false
	case strings.HasPrefix(id, "net:"):
		i, e := strconv.Atoi(id[4:])
		if e != nil || i < 0 || i >= len(ui.found) {
			return
		}
		ui.chosen, ui.typed, ui.reveal, ui.shift, ui.symbols = ui.found[i].SSID, "", false, false, false
		if ui.found[i].Open {
			ui.page = PageHome
			if err = ui.B.Join(rescue.Network{SSID: ui.chosen}); err == nil {
				ui.joining = ui.chosen
			}
		} else {
			ui.page = PagePassword
		}
	case strings.HasPrefix(id, "key:"):
		if len(ui.typed) < maxTyped {
			ui.typed += id[4:]
			ui.shift = false
		}
	case id == "del":
		if ui.typed != "" {
			_, n := utf8.DecodeLastRuneInString(ui.typed)
			ui.typed = ui.typed[:len(ui.typed)-n]
		}
	case id == "shift":
		ui.shift = !ui.shift
	case id == "sym":
		ui.symbols = !ui.symbols
	case id == "reveal":
		ui.reveal = !ui.reveal
	case id == "join":
		if err = ui.B.Join(rescue.Network{SSID: ui.chosen, Password: ui.typed}); err == nil {
			ui.page, ui.typed, ui.joining = PageHome, "", ui.chosen
		}
	}
	var no *rescue.Refused
	if errors.As(err, &no) {
		ui.message, ui.bad = ui.refusal(no.Why), true
	}
}

// notAllowed says why "allow" let nobody in, and asks again from now.
func (ui *UI) notAllowed() {
	why := ""
	switch {
	case ui.B.WaitingKey() != "":
		ui.message = say(ui.Lang, "allow_failed_key")
	case ui.B.Waiting() > 1:
		why = "approve_crowd"
	case ui.B.Approved():
		why = "approve_taken"
	default:
		ui.message = say(ui.Lang, "allow_failed")
	}
	if text, ok := ui.B.Words(ui.Lang, why); ok {
		ui.message = text
	} else if why != "" {
		ui.message = say(ui.Lang, "allow_failed")
	}
	ui.bad = true
	now := ui.clock()
	ui.since, ui.until = now, now.Add(settle)
}

// refusal is the sentence for an action that was not taken on: the screen's own where it has one, else the
// rescue system's.
func (ui *UI) refusal(why string) string {
	if w, ok := words["refused_"+why]; ok {
		return w[ui.Lang]
	}
	if text, ok := ui.B.Words(ui.Lang, why); ok {
		return text
	}
	return say(ui.Lang, "refused_other")
}

// Display is where the screen is drawn: the framebuffer.
type Display interface {
	Canvas() *image.RGBA
	Present() error
}

// frame is how often the ring moves.
const frame = 100 * time.Millisecond

// breath is one breath of the ring.
const breath = 3 * time.Second

// Run draws on d and takes the touches until ctx ends.
func (ui *UI) Run(ctx context.Context, d Display, touches <-chan Touch) error {
	start := time.Now()
	tick := time.NewTicker(frame)
	defer tick.Stop()
	var hits []Hit
	broken := 0
	for {
		v := ui.View()
		v.Phase = float64(time.Since(start)%breath) / float64(breath)
		hits = Render(d.Canvas(), v)
		if err := d.Present(); err != nil {
			if broken++; broken > 50 {
				return err
			}
		} else {
			broken = 0
		}
		select {
		case <-ctx.Done():
			return nil
		case t, ok := <-touches:
			if !ok {
				touches = nil // the page and the keys remain
				continue
			}
			ui.Touch(t, hits)
		case <-tick.C:
		}
	}
}

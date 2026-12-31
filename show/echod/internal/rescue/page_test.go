//go:build linux

package rescue

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// pageState is something the page can look like: how the device got there, and what the page says then.
type pageState struct {
	name string
	of   setup
	out  bool // nobody is signed in
	why  Reason
	set  func(t *testing.T, v *visit)
	path string // what is sent, "" for just a look at the page
	form url.Values

	main  string   // the words of its one main button, "" for none
	shows []string // more of its words
	texts []string // and text that is not of the page's words
}

func damaged(t *testing.T, p Paths) { partition(t, p.Recovery, partSize, nil) }

func atHome(_ *testing.T, v *visit) {
	v.s.Conn.update(func(n *NetStatus) {
		n.State, n.SSID, n.Address, n.Names = NetHome, "Example Home", "192.0.2.20", []string{"rescue-mode-beef", "rescue-mode"}
	})
}

func onItsOwn(t *testing.T, v *visit) {
	unmarked(t, v)
	v.url = v.overOwn().url
}

// unmarked is the device's own network when the page could not have a listener of its own there.
func unmarked(_ *testing.T, v *visit) {
	v.s.Conn.update(func(n *NetStatus) {
		n.State, n.SSID, n.Address, n.Names = NetAP, "Rescue Mode", apAddress, nil
		n.Found = []Found{{SSID: "Example Home"}, {SSID: "Example Cafe", Open: true}}
	})
}

// also is several of them, one after the other.
func also(set ...func(*testing.T, *visit)) func(*testing.T, *visit) {
	return func(t *testing.T, v *visit) {
		for _, f := range set {
			f(t, v)
		}
	}
}

func noted(n note) func(*testing.T, *visit) {
	return func(_ *testing.T, v *visit) { v.s.note = n }
}

func ready(fw Firmware) func(*testing.T, *visit) {
	return func(_ *testing.T, v *visit) {
		fw.Sum, v.s.note = sum(newImage), note{key: "staged"}
		v.s.staged = &fw
	}
}

func working(job string, percent int) func(*testing.T, *visit) {
	return func(_ *testing.T, v *visit) { v.s.job, v.s.percent = job, percent }
}

func secondSystem(state string) func(*testing.T, *visit) {
	return func(t *testing.T, v *visit) {
		put(t, filepath.Join(v.s.Guard.p.Store, "slots/b.state"), []byte(state+"\n"))
	}
}

// looked is a browser that was at the page before, so that it counts as waiting for the button.
func looked(_ *testing.T, v *visit) { v.get("/") }

// another is a second browser that waits for the button.
func another(t *testing.T, v *visit) {
	other := v.bare()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	other.c = &http.Client{Jar: jar}
	other.get("/")
	other.get("/")
}

func noButton(_ *testing.T, v *visit) { v.s.noButton = true }

const longName = "ExampleNetworkWithTheLongestName"

// granted is another browser that is approved already.
func granted(t *testing.T, v *visit) {
	other := v.bare()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	other.c = &http.Client{Jar: jar}
	other.grant()
}

var pageStates = []pageState{
	{name: "approve", out: true, why: ReasonTries, set: atHome, shows: []string{"approve", "approve_wifi", "approve_text", "approve_moment", "approve_flash"}},
	{name: "approve-now", out: true, why: ReasonNoWiFi, set: also(atHome, looked), shows: []string{"approve_text", "approve_now"}},
	{name: "approve-taken", out: true, why: ReasonTries, set: also(atHome, looked, granted), shows: []string{"approve_taken", "approve_flash"}},
	{name: "approve-key-waiting", out: true, why: ReasonAsked, set: also(atHome, looked, othersKeyWaits), shows: []string{"key_outside"}, texts: []string{sampleFingerprint}},
	{name: "approve-crowd", out: true, why: ReasonTries, set: also(atHome, looked, another), shows: []string{"approve_crowd"}},
	{name: "approve-no-button", out: true, why: ReasonTries, set: also(atHome, noButton), shows: []string{"approve_no_button"}},
	{name: "approve-own-wifi", out: true, why: ReasonNoWiFi, set: also(onItsOwn, looked), shows: []string{"approve_now"}},
	{name: "approve-first", out: true, why: ReasonTries, set: atHome, path: "/restart", shows: []string{"approve_first", "approve_text"}},
	{name: "own-wifi", why: ReasonTries, set: onItsOwn, main: "wifi_go", shows: []string{"card_wifi", "card_flash", "flash_offline", "advanced", "slots_go", "browser", "approved", "err_key_home"}, texts: []string{"http://192.168.77.1", `id="wifi"`}},
	{name: "no-wifi", why: ReasonNoWiFi, set: onItsOwn, main: "wifi_go", shows: []string{string(ReasonNoWiFi), "card_wifi", "wifi_sealed", "noscript"}},

	{name: "main", of: setup{prev: true, trial: "sum"}, why: ReasonTries, set: atHome, main: "flash_go", shows: []string{"flash_system", "parts", "prev_ask", "slot_good", "key_go"}, texts: []string{"http://rescue-mode.local", `<details class="wide"><summary`}},
	{name: "asked", why: ReasonAsked, set: atHome, main: "restart_go"},
	{name: "no-image", of: setup{image: damaged}, why: ReasonNoImage, set: atHome, main: "flash_go", shows: []string{"flash_boot", "restart_no_image"}},
	{name: "no-image-previous", of: setup{image: damaged, prev: true}, why: ReasonNoImage, set: atHome, main: "flash_go", shows: []string{"flash_boot", "prev_ask", "prev_yes"}},
	{name: "no-previous", why: ReasonNoPrev, set: atHome, main: "flash_go", shows: []string{"flash_boot"}},
	{name: "no-store", of: setup{noStore: true}, why: ReasonTries, set: atHome, main: "restart_go", shows: []string{"store_none"}},

	{name: "no-system", why: ReasonNoSystem, set: atHome, main: "flash_go", shows: []string{string(ReasonNoSystem), "flash_system"}},
	{name: "no-system-no-store", of: setup{noStore: true}, why: ReasonNoSystem, set: atHome, main: "restart_go", shows: []string{string(ReasonNoSystem), "store_none"}},
	{name: "no-system-offline", why: ReasonNoSystem, set: also(onItsOwn, secondSystem("bad")), main: "wifi_go", shows: []string{string(ReasonNoSystem), "flash_offline"}},
	{name: "unsaved", why: ReasonNoWiFi, set: also(atHome, func(_ *testing.T, v *visit) {
		v.s.Conn.update(func(n *NetStatus) { n.Unsaved = true })
	}), main: "restart_go", shows: []string{"net_unsaved"}},

	{name: "offline-second-system", why: ReasonTries, set: onItsOwn, main: "wifi_go", shows: []string{"flash_offline", "slots_go", "fetch_offline", "browser"}, texts: []string{`href="#wifi"`, `id="wifi"`}},
	{name: "offline", why: ReasonTries, set: also(onItsOwn, secondSystem("bad")), main: "wifi_go", shows: []string{"flash_offline", "slot_bad"}, texts: []string{`id="wifi"`, "Example Cafe"}},
	{name: "offline-no-image", of: setup{image: damaged}, why: ReasonNoImage, set: onItsOwn, main: "wifi_go"},
	{name: "wifi-failed", why: ReasonTries, set: also(onItsOwn, secondSystem("bad"), func(_ *testing.T, v *visit) {
		v.s.Conn.update(func(n *NetStatus) { n.Failed = "Example Home" })
	}), main: "wifi_go", shows: []string{"wifi_failed"}},
	{name: "wifi-changing", why: ReasonTries, set: also(onItsOwn, secondSystem("bad")), path: "/wifi", form: url.Values{"ssid": {"Example Home"}}, main: "wifi_go", shows: []string{"joining", "joining_router", "joining_back"}, texts: []string{"http://rescue-mode-beef.local"}},
	{name: "long-names", why: ReasonTries, set: also(onItsOwn, secondSystem("bad"), func(t *testing.T, v *visit) {
		put(t, filepath.Join(v.s.Guard.p.Store, "slots/a/etc/techo5-release"), []byte(strings.Repeat("a-homemade-system-", 6)))
		v.s.Conn.update(func(n *NetStatus) {
			n.SSID, n.Failed, n.Found = longName, longName, []Found{{SSID: longName, Open: true}}
		})
	}), main: "wifi_go", texts: []string{longName}},

	{name: "uploading", why: ReasonTries, set: also(atHome, working("upload", -1)), shows: []string{"job_upload", "plug"}},
	{name: "downloading", why: ReasonTries, set: also(atHome, working("fetch", 42)), shows: []string{"job_fetch"}, texts: []string{"42 %"}},
	{name: "installing", why: ReasonNoImage, set: also(atHome, working("install", -1), func(_ *testing.T, v *visit) { v.s.writing = true }), shows: []string{"job_install", "image_writing"}},
	{name: "restarting", why: ReasonFixed, set: also(atHome, working("restart", -1), noted(note{key: "restarting"})), shows: []string{"restarting"}},

	{name: "offer", why: ReasonTries, set: also(atHome, func(_ *testing.T, v *visit) {
		v.s.offer, v.s.note = &Offer{Version: "v1.0.20", Sum: sum(newImage), Kinds: []string{KindSystem, KindBoot}}, note{key: "offered"}
	}), main: "offer_system"},
	{name: "offer-no-image", of: setup{image: damaged}, why: ReasonNoImage, set: also(atHome, func(_ *testing.T, v *visit) {
		v.s.offer, v.s.note = &Offer{Version: "v1.0.20", Sum: sum(newImage), Kinds: []string{KindSystem, KindBoot}}, note{key: "offered"}
	}), main: "offer_boot"},
	{name: "ready-system", why: ReasonTries, set: also(atHome, ready(Firmware{Kind: KindSystem, Version: "v1.0.20", Size: 93_400_000})), main: "ready_go", shows: []string{"ready_system"}},
	{name: "ready-boot", why: ReasonTries, set: also(atHome, ready(Firmware{Kind: KindBoot, Version: "v1.0.20", Size: 9_400_000, Unsure: true})), main: "ready_go", shows: []string{"ready_boot", "ready_unsure"}},
	{name: "ready-old", why: ReasonTries, set: also(atHome, ready(Firmware{Kind: KindSystem, Version: "v1.0.2", Size: 93_400_000, Older: true, Expired: true})), main: "ready_go", shows: []string{"ready_older", "ready_expired"}},

	{name: "missing-files", why: ReasonTries, set: also(atHome, noted(note{key: "err_missing", list: []string{"upload_manifest", "upload_sig"}, bad: true})), main: "flash_go", shows: []string{"upload_manifest"}},
	{name: "failed", why: ReasonTries, set: also(atHome, noted(note{key: "err_reach", detail: "dial tcp: lookup files.example: no such host", bad: true})), main: "flash_go", shows: []string{"details"}, texts: []string{"no such host</p></details>"}},
	{name: "done", of: setup{prev: true, trial: "sum"}, why: ReasonFixed, set: also(atHome, noted(note{key: "done_boot"})), main: "restart_go", shows: []string{"done_boot", string(ReasonFixed), "image_trial"}},

	{name: "key-none", why: ReasonAsked, set: atHome, main: "restart_go", shows: []string{"key", "key_none", "key_go"}},
	{name: "key-waiting", why: ReasonAsked, set: also(atHome, keyWaits), shows: []string{"key_press", "key_press_text", "key_command", "key_press_warn", "key_cancel", "key_restart", "restart_go"}, texts: []string{sampleFingerprint, `class="wide press"`}},
	{name: "key-waiting-other", why: ReasonAsked, set: also(atHome, othersKeyWaits), shows: []string{"key_press", "key_restart"}, texts: []string{sampleFingerprint}},
	{name: "key-waiting-busy", why: ReasonAsked, set: also(atHome, keyWaits, working("install", -1)), shows: []string{"job_install", "key_press_busy"}},
	{name: "key-waiting-no-image", of: setup{image: damaged}, why: ReasonNoImage, set: also(atHome, keyWaits), shows: []string{"key_press", "image_none"}},
	{name: "key-pause", why: ReasonAsked, set: also(atHome, func(_ *testing.T, v *visit) {
		v.s.pauseUntil, v.s.note = v.s.now().Add(keyPause), note{key: "key_cancelled"}
	}), main: "restart_go", shows: []string{"key_cancelled", "err_key_pause", "key_http"}},
	{name: "key-active", why: ReasonAsked, set: also(atHome, keyKept(sampleOwnKey+"\n"), noted(note{key: "key_accepted", print: sampleFingerprint})), main: "restart_go", shows: []string{"key_active", "key_counts", "key_remove", "key_accepted", "key_not_mine"}, texts: []string{sampleFingerprint}},
	{name: "key-broken", why: ReasonAsked, set: also(atHome, keyKept("not a key\n")), main: "restart_go", shows: []string{"key_broken", "key_remove"}},
	{name: "key-private", why: ReasonAsked, set: also(atHome, noted(note{key: "err_key_private", bad: true})), main: "restart_go", shows: []string{"err_key_private"}},
	{name: "ready-own-key", why: ReasonTries, set: also(atHome, keyKept(sampleOwnKey+"\n"), ready(Firmware{Kind: KindSystem, Version: "v1.0.20", Size: 93_400_000, signer: sampleOwnKey})), main: "ready_go", shows: []string{"ready_own", "ready_system"}, texts: []string{sampleFingerprint}},
	{name: "offer-own-key", why: ReasonTries, set: also(atHome, keyKept(sampleOwnKey+"\n"), func(_ *testing.T, v *visit) {
		v.s.offer, v.s.note = &Offer{Version: "v1.0.20", Sum: sum(newImage), Kinds: []string{KindSystem, KindBoot}, signer: sampleOwnKey}, note{key: "offered"}
	}), main: "offer_system", shows: []string{"ready_own"}},
}

// html is what the page looks like in a state, in a language.
func (s pageState) html(t *testing.T, lang string) string {
	t.Helper()
	g := s.of.device(t)
	v := visitor(t, g)
	v.s.Reason = s.why
	if !s.out {
		v.signIn()
	}
	v.s.mu.Lock()
	v.s.note = note{}
	v.s.mu.Unlock()
	if s.set != nil {
		s.set(t, v)
	}
	// The device's own network wants the button for itself.
	if !s.out && !approved(v.get("/")) {
		v.signIn()
	}
	in := func(r *http.Request) { r.Header.Set("Accept-Language", lang) }
	if s.path == "" {
		_, b := v.do(http.MethodGet, "/", "", nil, in)
		return b
	}
	form := url.Values{}
	if s.path == "/wifi" {
		form = v.wifiForm(s.form.Get("ssid"), sampleKey(3))
	}
	for k, x := range s.form {
		form[k] = x
	}
	if !s.out {
		form.Set("token", v.token())
	}
	_, b := v.do(http.MethodPost, s.path, formType, strings.NewReader(form.Encode()), in)
	return b
}

var mainButton = regexp.MustCompile(`(?:<button(?: class="")?(?: disabled)?>|<summary class="btn ">)([^<]*)<`)

// Whatever is wrong, there is one thing to try first, and it has the one main button of the page.
func TestOneMainButton(t *testing.T) {
	for _, s := range pageStates {
		t.Run(s.name, func(t *testing.T) {
			for lang, code := range []string{en: "en", de: "de"} {
				b := s.html(t, code)
				var got []string
				for _, m := range mainButton.FindAllStringSubmatch(b, -1) {
					got = append(got, m[1])
				}
				switch {
				case s.main == "" && len(got) != 0, s.main != "" && len(got) != 1:
					t.Errorf("%s: main buttons %q", code, got)
				case s.main != "" && !strings.HasPrefix(got[0], esc(say(lang, s.main))):
					t.Errorf("%s: the main button is %q", code, got[0])
				}
				for _, key := range s.shows {
					if !strings.Contains(b, esc(say(lang, key))) {
						t.Errorf("%s: does not say %s", code, key)
					}
				}
				for _, text := range s.texts {
					if !strings.Contains(b, text) {
						t.Errorf("%s: no %q", code, text)
					}
				}
			}
		})
	}
}

// Putting the previous boot image back is asked about first: its button is behind the question.
func TestPutBackIsAskedAbout(t *testing.T) {
	const form = `<form method="post" action="/restore-boot">`
	seen := 0
	for _, s := range pageStates {
		b := s.html(t, "en")
		n := strings.Count(b, form)
		if seen += n; n != strings.Count(b, `</summary><p>`+esc(say(en, "prev_ask"))+`</p>`+form) {
			t.Errorf("%s: the button is not behind the question", s.name)
		}
	}
	if seen == 0 {
		t.Error("it is nowhere on the page")
	}
}

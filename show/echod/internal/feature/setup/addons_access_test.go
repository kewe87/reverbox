//go:build !panel

package setup

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func installedCard(s addons.Status) string {
	w := httptest.NewRecorder()
	addonsInstalled(w, "tok", addons.Get(), []addons.Status{s})
	return strings.Join(strings.Fields(w.Body.String()), " ")
}

func withAccess(t *testing.T, list []addons.Access) {
	t.Helper()
	was, wasNet := addonAccess, addonNoNetwork
	t.Cleanup(func() { addonAccess, addonNoNetwork = was, wasNet })
	addonAccess = func(*addons.Feature, string) []addons.Access { return list }
	addonNoNetwork = func() bool { return false }
}

func TestAnAddonsCardSaysItsNetworkAndItsHistory(t *testing.T) {
	s := addons.Status{ID: "x", Name: "Example", Author: "Somebody", Version: "1", Enabled: true, State: addons.StateRunning}

	withAccess(t, nil)
	body := installedCard(s)
	for _, want := range []string{"Network access not stated", "Access in the last 7 days", "Nothing recorded."} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q:\n%s", want, body)
		}
	}
	for _, no := range []string{"Careful: this add-on hears the room", `class="tag">0 refused`, "<details open>"} {
		if strings.Contains(body, no) {
			t.Errorf("has %q:\n%s", no, body)
		}
	}

	withAccess(t, []addons.Access{
		{Right: addonapi.CapNetInternet, Target: "203.0.113.10", Denied: true, Count: 3, Last: time.Date(2026, 11, 24, 12, 0, 0, 0, time.Local)},
		{Right: addons.AccessNet, Denied: true, Count: 2},
		{Right: addonapi.CapMicListen, Count: 1},
	})
	s.Capabilities = []string{addonapi.CapMicListen, addonapi.CapNetInternet}
	s.NetHosts = []string{"api.example.org:443"}
	body = installedCard(s)
	// The rows' words, without the spans that keep each group of them together.
	rows := strings.NewReplacer(`<span style="display:inline-block">`, "", "</span>", "", "&nbsp;", " ").Replace(body)
	for _, want := range []string{
		"Reaches these places on the internet: api.example.org:443.",
		"Careful: this add-on hears the room",
		`<span class="tag bad">5 refused</span>`,
		"<details open>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q:\n%s", want, body)
		}
	}
	for _, want := range []string{
		"<strong>Refused:</strong> Internet · 203.0.113.10 · 3 times, last 2026-11-24 12:00</li>",
		"<strong>Refused:</strong> Network (address unknown) · 2 times</li>",
		"<strong>Used:</strong> Microphone · once</li>",
	} {
		if !strings.Contains(rows, want) {
			t.Errorf("lacks %q:\n%s", want, rows)
		}
	}
	if strings.Contains(body, "Network access not stated") {
		t.Errorf("a declared network is called not stated:\n%s", body)
	}

	// A list of addresses is read out on the consent screen, and so is the warning.
	l := plexListing(true, "", false)
	l.Version.API, l.Version.Capabilities = 1, s.Capabilities
	l.Version.NetHosts = s.NetHosts
	w := httptest.NewRecorder()
	addonsAvailable(w, "tok", []addons.Listing{l})
	ask := w.Body.String()
	for _, want := range []string{"api.example.org:443", "Careful: this add-on hears the room"} {
		if !strings.Contains(ask, want) {
			t.Errorf("the consent screen lacks %q:\n%s", want, ask)
		}
	}
	l.Version.Capabilities, l.Version.NetHosts = []string{addonapi.CapMicListen, addonapi.CapNetDevice}, nil
	w = httptest.NewRecorder()
	addonsAvailable(w, "tok", []addons.Listing{l})
	if strings.Contains(w.Body.String(), "Careful: this add-on hears the room") {
		t.Error("warned of an add-on that hears but reaches nothing")
	}

	// What an update asks of the network, in the page's language.
	got := strings.Join(moreWords([]string{"the net.local capability", "unrestricted network access", "the whole internet",
		"the internet address a.example.org", "network access to Home Assistant"}), " | ")
	want := "Reaches devices and services on your home network | unrestricted network access | the whole internet | " +
		"the internet address a.example.org | network access to Home Assistant"
	if got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// The card never says more of a restriction than holds, nor that nothing happened when it could not
// tell, and the warning about what is heard follows what can really be sent.
func TestAnAddonsCardSaysWhatHolds(t *testing.T) {
	const warning = "Careful: this add-on hears the room"
	card := func(s addons.Status) string {
		s.ID, s.Name, s.Version, s.State, s.Enabled = "x", "Example", "1", addons.StateRunning, true
		return installedCard(s)
	}
	check := func(name, body string, want, not []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: lacks %q:\n%s", name, w, body)
			}
		}
		for _, n := range not {
			if strings.Contains(body, n) {
				t.Errorf("%s: has %q:\n%s", name, n, body)
			}
		}
	}
	mic := []string{addonapi.CapMicListen}
	words := []string{addonapi.CapVoiceTranscripts}

	withAccess(t, []addons.Access{{Right: addonapi.CapNetInternet, Others: true, Denied: true, Count: 17}})
	check("further addresses", card(addons.Status{}), []string{"and further destinations", "17 times"}, nil)

	withAccess(t, nil)
	check("open", card(addons.Status{Capabilities: words}), []string{"can reach your home network and the internet", warning}, nil)
	check("no network", card(addons.Status{Capabilities: mic, Network: catalog.NetworkNone}),
		[]string{"The add-on has no network access."}, []string{warning, "not stated"})
	check("Home Assistant", card(addons.Status{Capabilities: mic, Network: catalog.NetworkHomeAssistant}),
		[]string{"can reach Home Assistant only"}, []string{warning})
	check("sandbox internet", card(addons.Status{Capabilities: mic, Network: catalog.NetworkInternet}),
		[]string{"not your home network", warning}, nil)
	device := []string{addonapi.CapMicListen, addonapi.CapNetDevice}
	check("this device", card(addons.Status{Capabilities: device}),
		[]string{"reaches neither your home network nor the internet"}, []string{warning})
	check("switched off", card(addons.Status{Capabilities: device, NetOff: true}),
		[]string{"The network restriction is switched off on this device", warning},
		[]string{"reaches neither your home network"})
	check("not counted", card(addons.Status{Uncounted: true}),
		[]string{"Blocked connections could not be counted", "<details open>"}, []string{"Nothing recorded."})

	// The consent screen's warning does not give every add-on the network where this one's is held.
	ask := func(caps []string, sandbox *catalog.Sandbox) string {
		l := plexListing(true, "", false)
		l.Version.API, l.Version.Capabilities, l.Version.Sandbox = 1, caps, sandbox
		w := httptest.NewRecorder()
		addonsAvailable(w, "tok", []addons.Listing{l})
		return w.Body.String()
	}
	const all, held = "speaker, network and your Home Assistant connection", "to the network only as stated for this one"
	check("ask, silent", ask(words, nil), []string{all, warning, "can reach your home network and the internet"}, []string{held})
	check("ask, declared", ask(device, nil), []string{held}, []string{all, warning})
	check("ask, sandbox none", ask(mic, &catalog.Sandbox{Network: catalog.NetworkNone}),
		[]string{held, "The add-on has no network access."}, []string{all, warning})
}

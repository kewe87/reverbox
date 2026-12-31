package addons

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addons/catalog"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

func logAt(t *testing.T) (*accessLog, *fakeClock, string) {
	t.Helper()
	c := newFakeClock()
	path := filepath.Join(t.TempDir(), accessFile)
	return newAccessLog(path, c.Now), c, path
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func TestAccessHistoryCountsSevenDays(t *testing.T) {
	l, c, _ := logAt(t)
	start := c.Now()
	l.add("a", addonapi.CapMicListen, "", false, false, 1)
	l.add("a", addonapi.CapMicListen, "", false, false, 2)
	l.add("a", addonapi.CapNetInternet, "203.0.113.10", true, false, 3)
	c.set(start.Add(6 * 24 * time.Hour))
	l.add("a", addonapi.CapMicListen, "", false, false, 1)
	got := l.of("a")
	if len(got) != 2 || !got[0].Denied || got[0].Count != 3 || got[1].Count != 4 || !got[1].Last.Equal(c.Now().Truncate(time.Second)) {
		t.Errorf("after six days: %+v", got)
	}
	if n, id, latest := l.refused(); n != 3 || id != "a" || latest.Target != "203.0.113.10" {
		t.Errorf("refused %d by %q: %+v", n, id, latest)
	}
	c.set(start.Add(7 * 24 * time.Hour))
	got = l.of("a")
	if len(got) != 1 || got[0].Right != addonapi.CapMicListen || got[0].Count != 1 {
		t.Errorf("after seven days: %+v", got)
	}
	c.set(start.Add(20 * 24 * time.Hour))
	if got = l.of("a"); len(got) != 0 {
		t.Errorf("after twenty days: %+v", got)
	}
}

// A use that goes on is one for the day, however often it is told.
func TestAccessHistoryOfAUseThatGoesOn(t *testing.T) {
	l, c, _ := logAt(t)
	for range 5 {
		l.add("a", addonapi.CapHARead, "", false, true, 1)
		c.set(c.Now().Add(2 * time.Minute))
	}
	if got := l.of("a"); len(got) != 1 || got[0].Count != 1 || c.Now().Sub(got[0].Last) > 2*time.Minute {
		t.Errorf("%+v", got)
	}
}

// Nothing an add-on writes gets into the history: only rights the firmware knows and addresses.
func TestAccessHistoryKeepsNoContents(t *testing.T) {
	l, _, path := logAt(t)
	l.add("a", "what somebody said", "", true, false, 1)
	l.add("a", addonapi.CapNetInternet, "http://example.com/a?token=secret", true, false, 1)
	l.add("a", addonapi.CapNetInternet, "example.com", true, false, 1)
	l.add("a", addonapi.CapNetInternet, "fe80::1%wlan0", true, false, 1)
	l.flush(true)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{"said", "secret", "example", "wlan0"} {
		if strings.Contains(string(b), no) {
			t.Errorf("the file has %q: %s", no, b)
		}
	}
	if got := l.of("a"); len(got) != 1 || got[0].Target != "fe80::1" {
		t.Errorf("%+v", got)
	}
}

func TestAccessHistoryIsBounded(t *testing.T) {
	l, c, path := logAt(t)
	for n := range 500 {
		c.set(c.Now().Add(time.Second))
		l.add("a", addonapi.CapNetInternet, "203.0.113."+strconv.Itoa(n%250), true, false, 1)
	}
	got := l.of("a")
	with, total := 0, uint64(0)
	for _, a := range got {
		total += a.Count
		if a.Target != "" {
			with++
		}
	}
	if len(got) != accessTargets+1 || with != accessTargets || total != 500 {
		t.Errorf("%d entries, %d addresses, %d refusals", len(got), with, total)
	}
	// The file has a limit whatever the number of add-ons.
	for n := range 80 {
		id := "addon-" + strconv.Itoa(n)
		for m := range accessTargets {
			l.add(id, addonapi.CapNetInternet, "2001:db8:ffff:ffff:ffff:ffff:ffff:"+strconv.Itoa(100+m), true, false, 1)
		}
	}
	l.flush(true)
	st, err := os.Stat(path)
	if err != nil || st.Size() > accessFileBytes || st.Mode().Perm() != 0o600 {
		t.Fatalf("the file: %v, %v", st, err)
	}
}

// However many addresses an add-on is refused, what it used stays, a refusal of another right keeps
// its address, and the further ones are said to be further ones.
func TestRefusedAddressesDoNotHideWhatMatters(t *testing.T) {
	l, c, path := logAt(t)
	l.add("a", addonapi.CapCameraView, "", false, false, 1)
	for n := range 200 {
		c.set(c.Now().Add(time.Second))
		l.add("a", addonapi.CapNetInternet, "203.0.113."+strconv.Itoa(n), true, false, 1)
	}
	for _, right := range addonapi.Capabilities {
		l.add("a", right, "", true, false, 1)
	}
	l.add("a", addonapi.CapNetLocal, "192.168.1.9", true, false, 2)
	has := func(got []Access, ok func(Access) bool) bool { return slices.ContainsFunc(got, ok) }
	check := func(when string, got []Access) {
		t.Helper()
		if !has(got, func(a Access) bool { return a.Right == addonapi.CapCameraView && !a.Denied }) {
			t.Errorf("%s: the camera's use is gone", when)
		}
		if !has(got, func(a Access) bool { return a.Target == "192.168.1.9" && a.Count == 2 }) {
			t.Errorf("%s: the refusal in the home network lost its address", when)
		}
		if !has(got, func(a Access) bool {
			return a.Right == addonapi.CapNetInternet && a.Others && a.Count == 200-accessTargets
		}) {
			t.Errorf("%s: no line of the further addresses", when)
		}
	}
	check("kept", l.of("a"))
	l.flush(true)
	back := newAccessLog(path, c.Now)
	back.load(func(string) bool { return true })
	check("read back", back.of("a"))

	// A file over its bound gives up addresses, never a right.
	for n := range 80 {
		id := "addon-" + strconv.Itoa(n)
		l.add(id, addonapi.CapMicListen, "", false, false, 1)
		for m := range accessTargets {
			l.add(id, addonapi.CapNetInternet, "2001:db8:ffff:ffff:ffff:ffff:ffff:"+strconv.Itoa(100+m), true, false, 1)
		}
	}
	l.flush(true)
	st, err := os.Stat(path)
	if err != nil || st.Size() > accessFileBytes {
		t.Fatalf("the file: %v, %v", st, err)
	}
	for n := range 80 {
		got := l.of("addon-" + strconv.Itoa(n))
		refused := uint64(0)
		for _, a := range got {
			if a.Denied {
				refused += a.Count
			}
		}
		if refused != accessTargets || !has(got, func(a Access) bool { return a.Right == addonapi.CapMicListen }) {
			t.Fatalf("addon %d: %d refusals kept of %d: %+v", n, refused, accessTargets, got)
		}
	}
}

func TestAccessHistoryIsWrittenSeldomAndReadBack(t *testing.T) {
	l, c, path := logAt(t)
	read := func() string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
	l.add("a", addonapi.CapMicListen, "", false, false, 1)
	l.flush(false)
	first := read()
	if first == "" {
		t.Fatal("not written")
	}
	l.add("a", addonapi.CapMicListen, "", false, false, 1)
	c.set(c.Now().Add(accessWriteEvery - time.Second))
	l.flush(false)
	if read() != first {
		t.Error("written again within the interval")
	}
	c.set(c.Now().Add(time.Second))
	l.flush(false)
	if read() == first {
		t.Error("not written after the interval")
	}
	l.add("gone", addonapi.CapMicListen, "", false, false, 1)
	l.flush(true)

	back := newAccessLog(path, c.Now)
	back.load(func(id string) bool { return id == "a" })
	if got := back.of("a"); len(got) != 1 || got[0].Count != 2 {
		t.Errorf("read back: %+v", got)
	}
	if got := back.of("gone"); len(got) != 0 {
		t.Errorf("an add-on that is not installed: %+v", got)
	}
}

// Before the clock is set, a use has no time; it is dated once the clock is.
func TestAccessHistoryWithoutAClock(t *testing.T) {
	l, c, _ := logAt(t)
	real := c.Now()
	c.set(time.Unix(1000, 0))
	l.add("a", addonapi.CapMicListen, "", false, false, 1)
	if got := l.of("a"); len(got) != 1 || !got[0].Last.IsZero() {
		t.Fatalf("%+v", got)
	}
	c.set(real)
	if got := l.of("a"); len(got) != 1 || got[0].Last.IsZero() || got[0].Count != 1 {
		t.Errorf("%+v", got)
	}
}

// The manager keeps the history of installed add-ons only, ordinary rights only when refused, and lets
// it go with the add-on.
func TestAccessHistoryOfInstalledAddons(t *testing.T) {
	if !Supported() {
		t.Skip("no add-ons on this build")
	}
	r := newRig(t)
	r.serve(catalog.Catalog{Format: 1, Serial: 1, Addons: []catalog.Addon{entry("techo5-plex", r.version("techo5-plex", "0.1.0", nil))}})
	r.run()
	if err := r.m.Install(context.Background(), "techo5-plex", "0.1.0", r.shown("techo5-plex", "0.1.0"), true); err != nil {
		t.Fatal(err)
	}
	r.m.Access("nobody", addonapi.CapMicListen, serve.AccessUsed)
	r.m.Access("techo5-plex", addonapi.CapMedia, serve.AccessUsed)
	r.m.Access("techo5-plex", addonapi.CapMicListen, serve.AccessUsed)
	r.m.Access("techo5-plex", addonapi.CapMedia, serve.AccessDenied)
	got := r.m.History("techo5-plex")
	if len(got) != 2 || got[0].Right != addonapi.CapMedia || !got[0].Denied || got[1].Right != addonapi.CapMicListen {
		t.Errorf("%+v", got)
	}
	if n, id, _ := r.m.Refused(); n != 1 || id != "techo5-plex" {
		t.Errorf("refused %d by %q", n, id)
	}
	if len(r.m.History("nobody")) != 0 {
		t.Error("an add-on that is not there has a history")
	}
	// Written when the daemon stops.
	r.stopRun()
	if b, err := os.ReadFile(filepath.Join(r.m.root, accessFile)); err != nil || !strings.Contains(string(b), "mic.listen") {
		t.Errorf("after stopping: %q, %v", b, err)
	}
	if err := r.m.Remove("techo5-plex", false); err != nil {
		t.Fatal(err)
	}
	if len(r.m.History("techo5-plex")) != 0 {
		t.Error("the history stayed after the add-on was removed")
	}
}

func TestAccessSensors(t *testing.T) {
	if !Supported() {
		t.Skip("no add-ons on this build")
	}
	r := newRig(t)
	f := &Feature{Manager: r.m, sensors: newAccessSensors()}
	lang := "de"
	f.lang.Store(&lang)
	f.name()
	f.publishAccess()
	if f.sensors.refused.Name != "Abgelehnte Add-on-Zugriffe der letzten 7 Tage" || f.sensors.refused.Get() != 0 || f.sensors.latest.Get() != "Keiner" {
		t.Errorf("%q %v %q", f.sensors.refused.Name, f.sensors.refused.Get(), f.sensors.latest.Get())
	}
	r.m.history.add("some-addon", addonapi.CapNetInternet, "203.0.113.10", true, false, 4)
	f.publishAccess()
	if f.sensors.refused.Get() != 4 || f.sensors.latest.Get() != "some-addon: Internet (203.0.113.10), 4-mal" {
		t.Errorf("%v %q", f.sensors.refused.Get(), f.sensors.latest.Get())
	}
	long := describeRefusal("en", strings.Repeat("x", 400), Access{Right: addonapi.CapMicListen, Count: 1})
	if n := len([]rune(long)); n > stateMost+1 {
		t.Errorf("%d characters", n)
	}
}

// A right in the history has a short name of its own, in every language: not its consent sentence.
func TestRightWords(t *testing.T) {
	for lang, want := range map[string]map[string]string{
		"en": {addonapi.CapNetInternet: "Internet", addonapi.CapNetLocal: "Home network", addonapi.CapMicListen: "Microphone",
			AccessNet: "Network (address unknown)"},
		"de": {addonapi.CapNetLocal: "Heimnetz", addonapi.CapMicListen: "Mikrofon"},
	} {
		for right, words := range want {
			if got := RightWords(lang, right); got != words {
				t.Errorf("%s %s: %q, want %q", lang, right, got, words)
			}
		}
	}
	for _, lang := range []string{"en", "de", "ca", "ca-valencia", "es", "fr", "gl", "it", "ja", "nl", "pl", "ro", "tr"} {
		for _, c := range addonapi.Capabilities {
			if got := RightWords(lang, c); got == "" || strings.HasPrefix(got, "addon_right_") || got == c || len([]rune(got)) > 40 {
				t.Errorf("%s %s: %q", lang, c, got)
			}
		}
	}
}

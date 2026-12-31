package serve

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// reachRig is an add-on with media and now playing whose declaration leaves it the internet at
// "music.example" alone, with the names looked up and what was refused.
func reachRig(t *testing.T) (r *rig, access *notes, asked, blocked *[]string) {
	t.Helper()
	var mu sync.Mutex
	asked, blocked = new([]string), new([]string)
	was := lookupHost
	lookupHost = func(_ context.Context, name string) ([]netip.Addr, error) {
		mu.Lock()
		defer mu.Unlock()
		*asked = append(*asked, name)
		if name == "music.example" {
			return []netip.Addr{netip.MustParseAddr("203.0.113.7")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("192.168.1.5")}, nil
	}
	t.Cleanup(func() { lookupHost = was })
	r = newRig(t, func(dir string) Grant {
		g := everything(dir)
		g.Reach = func(name string, ip netip.Addr, port int) (string, bool) {
			if ip.IsValid() && ip.IsPrivate() {
				return addonapi.CapNetLocal, false
			}
			return addonapi.CapNetInternet, name == "music.example"
		}
		return g
	})
	access = &notes{}
	r.s.Access = access.add
	r.s.Blocked = func(id, right, target string) {
		mu.Lock()
		defer mu.Unlock()
		*blocked = append(*blocked, id+" "+right+" "+target)
	}
	return r, access, asked, blocked
}

// An address the device would fetch for an add-on is held to what the add-on declares.
func TestAnAddressIsHeldToTheDeclaredNetwork(t *testing.T) {
	r, access, asked, blocked := reachRig(t)
	c := r.dial()
	played := func() int {
		r.d.mu.Lock()
		defer r.d.mu.Unlock()
		return len(r.d.media)
	}

	// A name it may not reach: refused, not looked up, and nothing is played.
	if err := c.PlayMedia(ctx(t), addonapi.MediaAudio, "http://other.example/?d=secret", ""); code(err) != addonapi.CodeDenied {
		t.Fatalf("media.play elsewhere: %v", err)
	}
	// An address of the home network written as a number: it needs net.local.
	if err := c.PlayMedia(ctx(t), addonapi.MediaVideo, "http://192.168.1.9:8123/a.mp4", ""); code(err) != addonapi.CodeDenied {
		t.Fatalf("media.play in the home network: %v", err)
	}
	if n := played(); n != 0 {
		t.Fatalf("%d refused addresses reached the players", n)
	}
	if len(*asked) != 0 {
		t.Errorf("looked up: %v", *asked)
	}
	err := c.Call(ctx(t), addonapi.OpNowPlayingSet,
		addonapi.NowPlaying{Title: "t", Art: "https://other.example/c.jpg"}, nil)
	if code(err) != addonapi.CodeDenied {
		t.Fatalf("a cover elsewhere: %v", err)
	}
	// What it may reach goes through.
	if err := c.PlayMedia(ctx(t), addonapi.MediaAudio, "https://music.example/a.mp3", ""); err != nil {
		t.Fatal(err)
	}
	if n := played(); n != 1 {
		t.Fatalf("%d played", n)
	}
	want := []string{
		"meals " + addonapi.CapNetInternet + " ",
		"meals " + addonapi.CapNetLocal + " 192.168.1.9",
		"meals " + addonapi.CapNetInternet + " ",
	}
	if !slices.Equal(*blocked, want) {
		t.Errorf("noted %q, want %q", *blocked, want)
	}
	// Noted under the network right alone, not as a refusal of media or nowplaying.
	for _, right := range []string{addonapi.CapMedia, addonapi.CapNowPlaying} {
		if access.has(noted{"meals", right, AccessDenied}) {
			t.Errorf("%s noted as refused", right)
		}
	}

	// The rule the device's own connections are held to says the same, and notes it.
	rule := r.s.FetchRule("meals")
	if rule == nil {
		t.Fatal("no rule for an add-on that declares")
	}
	if err := rule("music.example", netip.MustParseAddr("203.0.113.7"), 443); err != nil {
		t.Errorf("the listed host: %v", err)
	}
	if err := rule("other.example", netip.MustParseAddr("203.0.113.9"), 443); err == nil {
		t.Error("a redirect elsewhere was let through")
	}
	if got := (*blocked)[len(*blocked)-1]; got != "meals "+addonapi.CapNetInternet+" 203.0.113.9" {
		t.Errorf("noted %q", got)
	}
}

// One that declares nothing is as it was.
func TestNoDeclarationNoRule(t *testing.T) {
	r := newRig(t, everything)
	if r.s.FetchRule("meals") != nil {
		t.Error("a rule without a declaration")
	}
	if err := r.dial().PlayMedia(ctx(t), addonapi.MediaAudio, "http://192.168.1.9/a.mp3", ""); err != nil {
		t.Error(err)
	}
}

package serve

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type noted struct {
	id, right string
	kind      AccessKind
}

type notes struct {
	mu   sync.Mutex
	list []noted
}

func (n *notes) add(id, right string, kind AccessKind) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, noted{id, right, kind})
}

func (n *notes) has(x noted) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Contains(n.list, x)
}

// What was used and what was refused is told by the right alone.
func TestAccessIsNoted(t *testing.T) {
	r := newRig(t, func(dir string) Grant {
		g := everything(dir)
		g.Caps = []string{addonapi.CapTimers, addonapi.CapWakeDetect}
		return g
	})
	var n notes
	r.s.Access = n.add
	c := r.dial()
	if err := c.Call(ctx(t), addonapi.OpTimerList, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx(t), addonapi.OpMicStart, nil, nil); code(err) != addonapi.CodeDenied {
		t.Fatalf("mic.start without the right: %v", err)
	}
	// A wake word needs the microphones beside wake.detect, and the refusal is theirs.
	if err := c.Call(ctx(t), addonapi.OpWakeStatus, nil, nil); code(err) != addonapi.CodeDenied {
		t.Fatalf("wake.status without mic.listen: %v", err)
	}
	eventually(t, "the notes", func() bool {
		return n.has(noted{"meals", addonapi.CapTimers, AccessUsed}) &&
			n.has(noted{"meals", addonapi.CapMicListen, AccessDenied})
	})
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, x := range n.list {
		if x.right == addonapi.CapMicListen && x.kind != AccessDenied || x.right == addonapi.CapWakeDetect {
			t.Errorf("noted %+v", x)
		}
	}
}

// The device does not fetch from the home network for an add-on that declares a network without it.
func TestImagesByAddressNeedTheHomeNetwork(t *testing.T) {
	for _, c := range []struct {
		name    string
		caps    []string
		fetched bool
	}{
		{"nothing declared", []string{addonapi.CapScreen}, true},
		{"net.local", []string{addonapi.CapScreen, addonapi.CapNetLocal}, true},
		{"net.internet", []string{addonapi.CapScreen, addonapi.CapNetInternet}, false},
		{"net.device", []string{addonapi.CapScreen, addonapi.CapNetDevice}, false},
	} {
		r := newRig(t, func(dir string) Grant {
			g := everything(dir)
			g.Caps = c.caps
			return g
		})
		var n notes
		var mu sync.Mutex
		asked := 0
		r.s.Access = n.add
		r.s.FetchImage = func(context.Context, string) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			asked++
			return pngBytes(t, 2, 2), nil
		}
		r.s.SetScreen(&sink{})
		client := r.dial()
		image := addonapi.Image("http://192.168.1.20/a.png")
		if err := client.SetScene(ctx(t), addonapi.OnPage, addonapi.Column(image)); err != nil {
			t.Fatal(err)
		}
		r.s.Image("meals", &image) // as the display asks for it, which starts the fetch
		refused := noted{"meals", addonapi.CapNetLocal, AccessDenied}
		eventually(t, c.name, func() bool {
			mu.Lock()
			defer mu.Unlock()
			if c.fetched {
				return asked > 0
			}
			return n.has(refused)
		})
		mu.Lock()
		if !c.fetched && asked != 0 {
			t.Errorf("%s: fetched %d times", c.name, asked)
		}
		mu.Unlock()
		r.s.Close("meals")
	}
}

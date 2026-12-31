package voice

import (
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// In an empty room nothing streams to Home Assistant's wake word engine, a stream running stops, and it
// is back with somebody there. A button opens a turn all the same.
func TestNoStreamToHomeAssistantFromAnEmptyRoom(t *testing.T) {
	empty := false
	was := roomEmpty
	EmptyRoomBy(func() bool { return empty })
	t.Cleanup(func() { roomEmpty = was })

	w := newWatcher(t, config.OnHA{Stream: true})
	w.ha.start = func(string) error { return nil }
	w.handle(event{kind: evWatch})
	if w.watch == nil || w.opened() != 1 {
		t.Fatalf("no stream with somebody there: %+v", w.watch)
	}
	w.handle(event{kind: evWakeStart})

	empty = true
	w.handle(event{kind: evWatch})
	if w.watch != nil && !w.watch.closing {
		t.Fatal("the stream runs on in an empty room")
	}
	w.handle(event{kind: evRunEnd})
	w.later(drainFor * 2)
	w.handle(event{kind: evWatch})
	if w.watch != nil || w.opened() != 1 {
		t.Fatalf("a stream opened in an empty room: %d runs", w.opened())
	}

	w.handle(event{kind: evStart, slot: 0, at: w.at})
	w.flush()
	if w.phase != phaseListening {
		t.Fatalf("a button in an empty room opened no turn: %s", w.phase)
	}
	w.handle(event{kind: evCancel})
	w.handle(event{kind: evRunEnd})

	empty = false
	before := w.opened()
	w.later(drainFor * 2)
	if w.watch == nil || w.opened() != before+1 {
		t.Fatal("no stream once somebody is there again")
	}
}

package voice

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
)

// With Wake word during replies off, a turn that cuts a reply off sends nothing from while the device
// spoke, whether or not the echo canceller would have taken the reply out.
func TestADeafDeviceSendsNothingHeardWhileItSpoke(t *testing.T) {
	const closing = 600 * time.Millisecond
	r := newWakeRig(t, "Home Assistant 2026.5.3")
	_ = config.Set().Wake(0).Tone(config.ToneNone)
	_ = config.Set().Microphone().Cancel(true)
	_ = config.Set().DeafInReplies(true)
	r.handle(event{kind: evStart, slot: 0, woke: true, at: r.at})
	r.drain()
	r.think()
	r.enter(phaseReplying)

	var took []time.Duration
	listen := r.listen
	r.listen = func(name string, d time.Duration) (<-chan []int16, []int16, func()) {
		took = append(took, d)
		return listen(name, d)
	}
	heard := r.at
	r.wakeCrossed(0, 1, 0.97, heard, time.Time{})
	r.handle(event{kind: evStart, slot: 0, woke: true, at: heard})
	r.mu.Lock()
	r.at = r.at.Add(closing)
	r.mu.Unlock()
	r.handle(event{kind: evRunEnd})
	r.drain()

	// The reply was cut closing ago: a reach back of that or more holds the device's own voice. What a
	// turn that opens at once takes (historyFor) stays.
	if r.phase != phaseListening || len(took) != 1 || took[0] >= closing || took[0] < mic.History {
		t.Errorf("phase %s, history taken %v, want one from %v up to less than %v", r.phase, took, mic.History, closing)
	}
}

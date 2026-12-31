package mute

import (
	"log/slog"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/privacy"
	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// The empty room's mute (feature/emptyroom). It is the same cut as anybody's, with these differences: no
// sound, no ring, nothing saved, and it is software's to take back. Only ever put on microphones that are
// live, so a mute somebody chose is never taken over, and never lifted with it; and whatever somebody
// asks for while it is on makes the mute theirs (set, pressedInRoom).

// RoomCanMute is whether an empty room may be offered a mute here: not without a microphone, nor where
// software can cut the microphones and never give them back (privacy.Releaser). With no line at all the
// answer is yes, as the mute switch is put up too.
func (m *Mute) RoomCanMute() bool {
	if !layout.HasMicrophone() {
		return false
	}
	if m.line == nil {
		return true
	}
	_, ok := m.line.(privacy.Releaser)
	return ok
}

// ByRoom is whether the mute on now is the empty room's.
func (m *Mute) ByRoom() bool { return m.byRoom.Load() }

// MutedByUser is Muted less the empty room's mute, which whoever starts to use the microphones lifts.
// It is what the screen says (the room's own shows on none; Home Assistant has its switch and sensor).
func (m *Mute) MutedByUser() (bool, error) {
	on, err := m.Muted()
	if !on || !m.ByRoom() {
		return on, err
	}
	// The button or a physical switch can cut them as well, under the room's cut.
	if line, ok := m.line.(privacy.RoomAware); ok {
		return line.WithoutRoom()
	}
	return false, err
}

// setByRoom notes whether the mute on now is the empty room's, for the camera too (privacy.CameraOff).
func (m *Mute) setByRoom(on bool) {
	m.byRoom.Store(on)
	privacy.SetRoomCut(on)
}

// ForRoom cuts the microphones while want says so, and gives back a cut made this way once it no longer
// does. want is asked with mu held, so that a press or a switch comes either before it or after it; it
// must not call back into anything here that takes mu.
func (m *Mute) ForRoom(want func() bool) {
	line, ok := m.line.(privacy.Releaser)
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// A button that is down has a tap on its way, which is to find the mute as it was pressed on. One
	// that reads down for longer than any hold is a release that was lost, and not waited for.
	if down, went := m.pressedState(); down && time.Since(went) < keepHoldFor {
		return
	}
	if want() {
		m.takeForRoom(line)
	} else if m.byRoom.Load() {
		m.giveBack(line)
	}
}

// takeForRoom is ForRoom cutting. Held with mu.
func (m *Mute) takeForRoom(line privacy.Releaser) {
	is, err := m.line.Get()
	if err != nil {
		return
	}
	if m.byRoom.Load() {
		if !is { // let go from under the room
			m.setByRoom(false)
			m.roomShows(false)
		}
		return
	}
	// Somebody's mute already, or a move of the line that is not published yet.
	if is || m.sw.Get() {
		return
	}
	m.setByRoom(true) // before the cut, so that the camera never sees it as anybody else's
	if err := m.line.Set(true); err != nil {
		slog.Error("microphone mute: cutting the microphones for an empty room failed", "err", err)
		_ = line.ReleaseOwn()
		m.setByRoom(false)
		return
	}
	m.await(false)
	if on, err := m.line.Get(); err != nil || !on {
		slog.Error("microphone mute: the microphones did not cut for an empty room", "err", err)
		_ = line.ReleaseOwn()
		m.setByRoom(false)
		return
	}
	slog.Info("microphone mute: the room is empty")
	m.roomShows(true)
}

// giveBack is ForRoom taking its cut off. A release that fails leaves it the room's, and is tried again at
// the next look. Held with mu.
func (m *Mute) giveBack(line privacy.Releaser) {
	if err := line.ReleaseOwn(); err != nil {
		slog.Error("microphone mute: giving the microphones back after an empty room failed", "err", err)
		return
	}
	muted, err := m.line.Get()
	if err != nil {
		slog.Error("reading mute state failed", "err", err)
		return
	}
	m.setByRoom(false)
	m.roomShows(muted)
	if muted {
		// The button holds them too: that mute is somebody's, and kept as any other of theirs.
		m.save(true)
	}
	slog.Info("microphone mute: somebody may be in the room", "muted", muted)
}

// roomShows publishes a move the room made: the switch, the lamp and whoever follows the microphones,
// with no sound and nothing saved. Held with mu.
func (m *Mute) roomShows(muted bool) {
	m.sw.Set(muted)
	if m.ring != nil {
		m.show(component.ChosenEffect(m.ring))
	}
	if muted && m.led != nil {
		m.applyBrightness(config.Get().Microphone.LEDBright)
	}
	if !muted {
		mic.Rewire() // as after any release (announced)
	}
	m.Changed.Emit(muted)
}

// pressedInRoom is the button pressed on the room's mute: somebody wants to be heard. The room's cut comes
// off and what the line then reads is published as theirs. Where the hardware acted on the press and has a
// half of its own, that half can be on now (the Echo 2nd gen on Linux 6.1, the Shows' latch): the
// microphones then stay cut as the button's mute, and the next press gives them back. Held with mu.
func (m *Mute) pressedInRoom(line privacy.Releaser) {
	acted := m.line.HardwareActs(true)
	if acted {
		time.Sleep(m.line.Lag()) // the hardware has its say first
	}
	// Where the press and software share one state, the press has given it back already, and a release
	// here could only lift a second press.
	if _, one := m.line.(interface{ OneState() }); !(acted && one) {
		if err := line.ReleaseOwn(); err != nil {
			slog.Error("toggling mute failed", "err", err)
			return
		}
	}
	m.setByRoom(false)
	m.publishRead(true)
}

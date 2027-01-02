package mic

import (
	"sync/atomic"

	"github.com/HuskerMinion/techo5/echod/internal/hardware/privacy"
)

// deaf is set while the device is not to listen although nothing is muted (feature/listengate). It is
// apart from the mute: it shows as no mute, and leaves a mute as it was.
var deaf atomic.Bool

// SetDeaf has every listener handed silence, or sound again.
func SetDeaf(on bool) { deaf.Store(on) }

// Deaf is whether SetDeaf has the microphones silenced.
func Deaf() bool { return deaf.Load() }

// silenced is whether what the microphones hear is not to be handed on.
func silenced() bool { return privacy.SoftwareCut() || deaf.Load() }

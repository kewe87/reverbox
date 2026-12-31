package addonhost

import (
	"github.com/HuskerMinion/techo5/echod/internal/hardware/mic"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

var _ serve.VoiceLeveler = (*device)(nil)

// VoiceLevel is how loud a voice turn is (serve.VoiceLeveler): the talker's level while the device
// listens, the level of the reply being said while it replies, as the light ring shows them.
func (d *device) VoiceLevel(state string) float64 {
	if state == addonapi.VoiceReplying {
		return speaker.Get().SaidLevel()
	}
	return mic.Get().Level()
}

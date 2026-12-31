package addonapi

import (
	"context"
	"time"
)

// How loud a voice turn is, for an add-on that draws one itself. It is sent only to a connection that
// asked with voice.levels, of an add-on with voice.events, and only while the device listens or replies.
// A device from before it answers voice.levels with an error, which an add-on can ignore.

const (
	// OpVoiceLevels turns the levels on or off for this connection (VoiceLevels).
	OpVoiceLevels = "voice.levels"
	// EventVoiceLevel is one reading (VoiceLevel).
	EventVoiceLevel = "voice.level"
)

// VoiceLevelEvery is how far apart the readings are.
const VoiceLevelEvery = 100 * time.Millisecond

// VoiceLevels is the arguments of voice.levels.
type VoiceLevels struct {
	On bool `json:"on"`
}

// VoiceLevel is a voice.level event's data: Level from 0 to 1 is how loud the talker is while State is
// VoiceListening, and how loud the reply is being said while it is VoiceReplying.
type VoiceLevel struct {
	State string  `json:"state"`
	Level float64 `json:"level"`
}

// VoiceLevels has this connection sent voice.level events, or stops them. They arrive on Events
// (Event.Decode into VoiceLevel).
func (c *Client) VoiceLevels(ctx context.Context, on bool) error {
	return c.Call(ctx, OpVoiceLevels, VoiceLevels{On: on}, nil)
}

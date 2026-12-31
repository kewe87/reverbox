package main

import (
	"math"
	"time"
)

// VoiceLevel is a made-up loudness for a voice turn (serve.VoiceLeveler), rising and falling a few times a
// second, as speech does.
func (d *fake) VoiceLevel(string) float64 {
	return 0.5 + 0.4*math.Sin(float64(time.Now().UnixMilli())/120)
}

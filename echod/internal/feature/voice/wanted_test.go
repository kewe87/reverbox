package voice

import (
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"
)

// A question from Home Assistant says it wants the microphones before the answer's turn looks at them,
// and goes on saying so until that turn is asked for. A plain announcement does not.
func TestAQuestionSaysItWantsTheMicrophones(t *testing.T) {
	c := idleTurn(t)
	var wanted int
	t.Cleanup(MicNeeded.Listen(func(struct{}) { wanted++ }))
	url, release := heldSpeech(t)

	c.announce(esphome.Announce{MediaID: url, Text: "Are you there?", StartConversation: true})
	if wanted != 1 || c.asking.Load() != 1 {
		t.Fatalf("wanted %d, asking %d while the question is asked", wanted, c.asking.Load())
	}
	close(release)
	next(t, c, evStart)
}

func TestAPlainAnnouncementWantsNoMicrophones(t *testing.T) {
	c := idleTurn(t)
	var wanted int
	t.Cleanup(MicNeeded.Listen(func(struct{}) { wanted++ }))
	url, release := heldSpeech(t)
	close(release)

	c.announce(esphome.Announce{MediaID: url, Text: "The washing is done."})
	if wanted != 0 || c.asking.Load() != 0 {
		t.Fatalf("wanted %d, asking %d", wanted, c.asking.Load())
	}
}

//go:build reverbox

package config

import "testing"

func TestTheReverboxEditionStartsDeafInReplies(t *testing.T) {
	if !Defaults().Wake.DeafInReplies {
		t.Error("Wake word during replies should be off to begin with in the Reverbox edition")
	}
}

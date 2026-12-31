package mic

import "testing"

// The helper is looked up once, however often its presence is asked for.
func TestHaveWebRTCLooksOnce(t *testing.T) {
	savedFind, savedHave := findHelper, haveWebRTC
	t.Cleanup(func() { findHelper, haveWebRTC = savedFind, savedHave })
	looked := 0
	findHelper = func() string { looked++; return "/somewhere/" + WebRTCHelper }
	haveWebRTC = onceWebRTC()

	for range 3 {
		if !HaveWebRTC() {
			t.Fatal("a helper that was found is not said")
		}
	}
	if looked != 1 {
		t.Errorf("looked up %d times", looked)
	}
}

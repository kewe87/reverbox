package voice

import "testing"

// A panel add-on's picture counts as a video running, and a stop for the video reaches it too.
func TestPanelVideoIsAVideo(t *testing.T) {
	wasRunning, wasStop := panelVideoRunning, panelVideoStop
	t.Cleanup(func() { panelVideoRunning, panelVideoStop = wasRunning, wasStop })
	on, stopped := false, 0
	SetPanelVideo(func() bool { return on }, func() { on = false; stopped++ })
	if videoRunning() {
		t.Error("a video with nothing on")
	}
	on = true
	if !videoRunning() {
		t.Error("the add-on's picture is not a video")
	}
	stopVideo()
	if stopped != 1 || videoRunning() {
		t.Errorf("stopped %d times, still running %v", stopped, videoRunning())
	}
}

//go:build !dot && !panel

package display

import (
	"bytes"
	"errors"
	"image"
	"testing"
)

// The loading picture is drawn until the panel is taken, and a refused frame is the last one drawn. It
// moves, but for a brand with a plain start (brandPlainStart).
func TestShowLoadingEndsWhenThePanelIsTaken(t *testing.T) {
	var frames [][]byte
	showLoading(func(img *image.RGBA) error {
		frames = append(frames, bytes.Clone(img.Pix))
		if len(frames) == 4 {
			return errors.New("taken")
		}
		return nil
	}, image.Pt(960, 480))
	if len(frames) != 4 {
		t.Fatalf("%d frames, want 4", len(frames))
	}
	if moves := !bytes.Equal(frames[0], frames[3]); moves == brandPlainStart {
		t.Errorf("the picture moves: %v", moves)
	}
}

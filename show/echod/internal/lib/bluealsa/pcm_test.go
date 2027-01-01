//go:build linux

package bluealsa

import (
	"bytes"
	"testing"

	"github.com/godbus/dbus/v5"
)

// bluez-alsa 5 gives Volume as one byte per channel and takes it back the same way.
func TestVolumeBytes(t *testing.T) {
	for _, c := range []struct {
		in   []byte
		want int
	}{
		{[]byte{71, 71}, 71},
		{[]byte{32, 80}, 80},
		{[]byte{64}, 64},
		{[]byte{0x80 | 71, 50}, 50}, // the left channel muted
		{[]byte{}, 0},
	} {
		p := PCM{}
		p.update(map[string]dbus.Variant{"Volume": dbus.MakeVariant(c.in)})
		if got := p.Level(); got != c.want {
			t.Errorf("Level of %v = %d, want %d", c.in, got, c.want)
		}
	}
	if got := dbus.MakeVariant(volumeBytes(71, 2)).Signature().String(); got != "ay" {
		t.Errorf("signature %q, want ay", got)
	}
	if got := volumeBytes(71, 2); !bytes.Equal(got, []byte{71, 71}) {
		t.Errorf("volumeBytes(71, 2) = %v", got)
	}
	if got := volumeBytes(500, 1); !bytes.Equal(got, []byte{127}) {
		t.Errorf("volumeBytes(500, 1) = %v", got)
	}
}

// A stream's level is the louder channel's, a muted channel counts as 0, and volumeOf puts a level on
// both channels.
func TestLevel(t *testing.T) {
	for _, c := range []struct {
		volume uint16
		want   int
	}{
		{0x4747, 71},
		{0x7f7f, 127},
		{0x0000, 0},
		{0x2050, 80},
		{0xc747, 71}, // the left channel muted
		{0xffff, 0},
	} {
		if got := (PCM{Volume: c.volume}).Level(); got != c.want {
			t.Errorf("Level(%#04x) = %d, want %d", c.volume, got, c.want)
		}
	}
	if got := volumeOf(71); got != 0x4747 {
		t.Errorf("volumeOf(71) = %#04x", got)
	}
	if got := volumeOf(500); got != 0x7f7f {
		t.Errorf("volumeOf(500) = %#04x, want the top", got)
	}
}

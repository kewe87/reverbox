//go:build linux

package bluealsa

import (
	"bytes"
	"testing"

	"github.com/godbus/dbus/v5"
)

// A stream's level is the loudest channel's, and a muted channel counts as 0.
func TestLevel(t *testing.T) {
	for _, c := range []struct {
		volume []byte
		want   int
	}{
		{[]byte{0x47, 0x47}, 71},
		{[]byte{0x7f, 0x7f}, 127},
		{[]byte{0, 0}, 0},
		{[]byte{0x20, 0x50}, 80},
		{[]byte{0xc7, 0x47}, 71}, // the left channel muted
		{[]byte{0xff, 0xff}, 0},
		{[]byte{0x47}, 71}, // mono
		{nil, 0},
	} {
		if got := (PCM{Volume: c.volume}).Level(); got != c.want {
			t.Errorf("Level(%#v) = %d, want %d", c.volume, got, c.want)
		}
	}
}

// bluez-alsa 5 gives Volume as an array of bytes, one a channel.
func TestVolumeIsReadAsBytes(t *testing.T) {
	p := pcmFrom("/p", map[string]dbus.Variant{"Volume": dbus.MakeVariant([]byte{0x30, 0x40})})
	if !bytes.Equal(p.Volume, []byte{0x30, 0x40}) || p.Level() != 0x40 {
		t.Errorf("Volume = %#v, Level = %d", p.Volume, p.Level())
	}
}

// SetLevel writes an array of bytes, as long as the stream has channels.
func TestVolumeIsSetAsBytes(t *testing.T) {
	for _, c := range []struct {
		channels, level int
		want            []byte
	}{
		{2, 71, []byte{71, 71}},
		{1, 71, []byte{71}},
		{2, 500, []byte{127, 127}},
		{2, -1, []byte{0, 0}},
	} {
		var got dbus.Variant
		cl := &Client{put: func(_ dbus.ObjectPath, name string, v dbus.Variant) error {
			if name != "Volume" {
				t.Errorf("set %s", name)
			}
			got = v
			return nil
		}}
		if err := cl.SetLevel(PCM{Channels: c.channels}, c.level); err != nil {
			t.Fatal(err)
		}
		if b, ok := got.Value().([]byte); !ok || got.Signature().String() != "ay" || !bytes.Equal(b, c.want) {
			t.Errorf("SetLevel(%d channels, %d) wrote %v, want %#v", c.channels, c.level, got, c.want)
		}
	}
}

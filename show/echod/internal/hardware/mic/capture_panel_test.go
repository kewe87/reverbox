//go:build panel

package mic

import (
	"bytes"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/loopback"
)

// The speaker down holds the writer still while the microphone reads on: the reference is not lined
// up again on every read (it was, about eight times a second, each one logged).
func TestNoLineUpWhileTheSpeakerIsDown(t *testing.T) {
	c := &socketCapture{}
	loopback.Played.Write(make([]int16, 320))
	c.lineUp()
	at := c.offset
	for range 200 {
		c.read += 320
		c.lineUp()
	}
	if c.offset != at {
		t.Errorf("the reference moved from %d to %d with nothing played", at, c.offset)
	}

	// Once the writer moves again, the line-up follows it.
	loopback.Played.Write(make([]int16, 320))
	for range 50 {
		c.read += 320
		loopback.Played.Write(make([]int16, 320))
		c.lineUp()
	}
	if c.offset == at {
		t.Error("the reference never caught up with the writer once it moved again")
	}
}

// appBytes is the app's microphone stream as a test hands it over.
type appBytes struct {
	net.Conn
	r bytes.Reader
}

func (a *appBytes) Read(p []byte) (int, error)      { return a.r.Read(p) }
func (a *appBytes) SetReadDeadline(time.Time) error { return nil }

// While the app is not recording it sends zeros a little slower than the speaker plays. Nothing is
// lined up against them or said about it, and the reference is lined up once when sound is back.
func TestNoLineUpWhileTheAppIsNotRecording(t *testing.T) {
	const frames = 320 // 20 ms
	var said bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&said, nil)))
	defer slog.SetDefault(was)
	// As the listen gate has it: the flat watch holds still meanwhile.
	SetDeaf(true)
	defer SetDeaf(false)

	app := &appBytes{}
	c := &socketCapture{conn: app}
	p := make([]byte, frames*Channels*Bits/8)
	// read has one read's worth of the app's stream arrive while the speaker plays played samples.
	read := func(v byte, played int) {
		t.Helper()
		app.r.Reset(bytes.Repeat([]byte{v}, frames*2))
		loopback.Played.Write(make([]int16, played))
		if _, err := c.Read(p); err != nil {
			t.Fatal(err)
		}
	}
	linedUp := func() int { return strings.Count(said.String(), "lined up again") }
	at := func() int64 { return int64(loopback.Played.Written()) - (c.read - frames) - c.lag }

	for range 100 {
		read(1, frames)
	}
	for range 1500 { // half a minute dark, the zeros 2.5 % slow
		read(0, frames+8)
	}
	if n := linedUp(); n != 0 {
		t.Errorf("lined up %d times with nothing recorded", n)
	}

	SetDeaf(false)
	loopback.Played.Write(make([]int16, Rate/4)) // the app takes the microphone up: nothing arrives
	read(1, frames)
	if c.offset != at() {
		t.Errorf("after the dark the reference is %d samples off", at()-c.offset)
	}
	resumed := c.offset
	for range 500 {
		read(1, frames)
	}
	if c.offset != resumed || linedUp() != 0 {
		t.Errorf("lined up again after that: offset moved %d, %d messages", c.offset-resumed, linedUp())
	}
}

// A stream that sends nothing for a while is waited out, not given up on: the read returns the
// samples once they come, and the stream is marked quiet in between only.
func TestQuietStreamIsWaitedOut(t *testing.T) {
	was := quietLimit
	quietLimit = 20 * time.Millisecond
	defer func() { quietLimit = was }()

	app, daemon := net.Pipe()
	defer app.Close()
	c := &socketCapture{conn: daemon}
	done := make(chan error, 1)
	in := make([]byte, 4)
	go func() { done <- c.readFull(in) }()

	time.Sleep(80 * time.Millisecond)
	if _, err := app.Write([]byte{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("readFull: %v", err)
	}
	if string(in) != "\x01\x02\x03\x04" {
		t.Errorf("read %v", in)
	}
	if c.quiet {
		t.Error("still marked quiet after sound came")
	}

	// The app going away still ends the read.
	go func() { done <- c.readFull(in) }()
	_ = app.Close()
	if err := <-done; err == nil {
		t.Error("readFull returned nothing after the app closed the stream")
	}
}

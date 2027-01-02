package logd

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// A line that comes again and again is written once and then counted.
func TestARepeatedLineIsCounted(t *testing.T) {
	var buf bytes.Buffer
	h := NewHandler("t", &buf)
	if h.conn != nil {
		t.Skip("on Android")
	}
	buf.Reset() // a panel's build says here that there is no logcat, when it runs off a tablet
	log := slog.New(h)
	for range 198 {
		log.Warn("the link is down", "tries", 1)
	}
	log.Info("the link is up")
	log.Info("the link is up")
	h.Close()
	out := buf.String()
	if n := strings.Count(out, "\n"); n != 4 {
		t.Errorf("%d lines:\n%s", n, out)
	}
	if !strings.Contains(out, "the line above came 197 more times") || !strings.Contains(out, "came 1 more times") {
		t.Errorf("no count:\n%s", out)
	}
}

// One that goes on for long is counted while it does.
func TestALongRepeatIsCountedAsItGoes(t *testing.T) {
	var buf bytes.Buffer
	r := &repeats{}
	for now := 0.0; now <= 3*repeatEvery; now += 5 {
		r.holds(&buf, "Wsame", now)
	}
	if n := strings.Count(buf.String(), "more times"); n != 3 {
		t.Errorf("counted %d times:\n%s", n, buf.String())
	}
}

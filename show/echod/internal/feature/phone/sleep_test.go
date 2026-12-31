package phone

import (
	"context"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
)

// asleep has the Sleep sensor say the device's people are asleep.
func asleep(t *testing.T) {
	t.Helper()
	if err := config.Set().Presence().SleepSensor("binary_sensor.asleep"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
}

// While asleep a call from another device is turned away before anything sounds, Drop In included: the
// microphones stay shut.
func TestIntercomTurnedAwayWhileAsleep(t *testing.T) {
	for _, dropIn := range []bool{false, true} {
		p, peer := house(t)
		if err := config.Set().Home().DropIn(dropIn); err != nil {
			t.Fatal(err)
		}
		standInKnown(t, func(name, from string) bool { return from == peer.Address })
		asleep(t)
		if got, _ := firstAnswer(t, peer); got != msgNotNow {
			t.Fatalf("drop in %v: asleep, a call got %q", dropIn, got)
		}
		if st, holder := p.State(), speaker.Sound().Holder(); st.Phase != Idle || holder == "ringing" || holder == "drop in" {
			t.Fatalf("drop in %v: asleep, the device is %v and the speaker %q", dropIn, st.Phase, holder)
		}
	}
}

// Quiet hours alone leave calls as they were, and so does a sensor's last word with no Sleep sensor
// chosen.
func TestIntercomRingsWithoutASleepSensor(t *testing.T) {
	p, peer := house(t)
	if err := config.Set().Speaker().QuietHours("00:00-23:59"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Presence().Asleep(true); err != nil {
		t.Fatal(err)
	}
	if got, _ := firstAnswer(t, peer); got != msgRinging {
		t.Fatalf("with no Sleep sensor, a call got %q", got)
	}
	waitFor(t, "ringing", func() bool { return p.State().Phase == Ringing })
	p.Hangup()
	waitFor(t, "idle", func() bool { return p.State().Phase == Idle })
}

// The ring of a call coming in, over the phone line as well, is silent while asleep.
func TestNoRingToneWhileAsleep(t *testing.T) {
	house(t)
	waitFor(t, "a free speaker", func() bool { return speaker.Sound().Holder() != "ringing" })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	awake := make(chan struct{})
	go func() { defer close(awake); ring(ctx, chimeRing()) }()
	waitFor(t, "the ring", func() bool { return speaker.Sound().Holder() == "ringing" })
	cancel()
	<-awake

	asleep(t)
	waitFor(t, "a free speaker", func() bool { return speaker.Sound().Holder() != "ringing" })
	sctx, scancel := context.WithCancel(context.Background())
	defer scancel()
	silent := make(chan struct{})
	go func() { defer close(silent); ring(sctx, chimeRing()) }()
	select {
	case <-silent:
	case <-time.After(time.Second):
		t.Error("asleep, the call rings")
		scancel()
		<-silent
	}
	if holder := speaker.Sound().Holder(); holder == "ringing" {
		t.Errorf("asleep, the speaker is %q", holder)
	}
}

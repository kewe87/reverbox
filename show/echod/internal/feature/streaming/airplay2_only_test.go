package streaming

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// onlyAirPlay2 is an image without the classic receiver (packages-rootfs.txt installs none), in a folder of
// the test's own: nqptp runs on, the AirPlay 2 receiver does what recv says, and each of its starts is a
// line in the file whose name is returned. The paths and timings are put back when the test ends.
func onlyAirPlay2(t *testing.T, recv string) (starts string) {
	t.Helper()
	dir := t.TempDir()
	config.Use(filepath.Join(dir, "state.json"))
	was, wasMost := restartFirst, restartMost
	wasRun, wasPending, wasNo, wasJump := runDir, airplayPendingFile, noAirPlay2, airplay2Jump
	wasRecv, wasClock, wasShm, wasClassic := shairport2Path, nqptpPath, nqptpShm, shairportPath
	wasMissing := airplay2Missing
	t.Cleanup(func() {
		restartFirst, restartMost = was, wasMost
		runDir, airplayPendingFile, noAirPlay2, airplay2Jump = wasRun, wasPending, wasNo, wasJump
		shairport2Path, nqptpPath, nqptpShm, shairportPath = wasRecv, wasClock, wasShm, wasClassic
		airplay2Missing = wasMissing
	})
	restartFirst, restartMost = 10*time.Millisecond, 20*time.Millisecond
	runDir, airplayPendingFile = dir, filepath.Join(dir, "airplay-pending")
	noAirPlay2, airplay2Jump = filepath.Join(dir, "no-airplay2"), filepath.Join(dir, "jump")
	script := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	starts = filepath.Join(dir, "starts")
	shairport2Path = script("receiver", "echo start >> '"+starts+"'\n"+recv)
	nqptpPath = script("nqptp", "exec sleep 5")
	nqptpShm = script("shm", "")
	shairportPath = filepath.Join(dir, "no-classic-receiver")
	return starts
}

// receive runs the AirPlay receiver for d and returns what it logged.
func receive(t *testing.T, d time.Duration) string {
	t.Helper()
	var log bytes.Buffer
	wasLog := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(wasLog)
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAirPlayReceiver(ctx, "Kitchen")
	}()
	select {
	case <-done:
	case <-time.After(d + 10*time.Second):
		t.Fatal("the receiver did not stop")
	}
	if ctx.Err() == nil {
		t.Error("AirPlay was left off before it was stopped")
	}
	return log.String()
}

func lines(path string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), "\n")
}

// Without the classic receiver, an AirPlay 2 receiver that keeps stopping is started again, well past
// airplay2Tries, and the program that is not there is never run.
func TestWithoutTheClassicReceiverAirPlay2IsTriedOn(t *testing.T) {
	starts := onlyAirPlay2(t, "exit 1")
	log := receive(t, 1500*time.Millisecond)
	if n := lines(starts); n <= airplay2Tries {
		t.Errorf("AirPlay 2 was started %d times, then left", n)
	}
	if strings.Contains(log, "no-classic-receiver") {
		t.Errorf("the classic receiver that is not there was run:\n%s", log)
	}
}

// What keeps AirPlay 2 from running is waited out, said once, where there is nothing else to run.
func TestWithoutTheClassicReceiverAirPlay2IsWaitedFor(t *testing.T) {
	starts := onlyAirPlay2(t, "exec sleep 5")
	asked := 0
	airplay2Missing = func() string {
		if asked++; asked <= 4 {
			return "the loopback is down"
		}
		return ""
	}
	log := receive(t, 1500*time.Millisecond)
	if n := lines(starts); n != 1 {
		t.Errorf("AirPlay 2 was started %d times once it could run, want 1", n)
	}
	if n := strings.Count(log, "the loopback is down"); n != 1 {
		t.Errorf("the reason was logged %d times, want once:\n%s", n, log)
	}
	if strings.Contains(log, "no-classic-receiver") {
		t.Errorf("the classic receiver that is not there was run:\n%s", log)
	}
}

// Without the classic receiver there is no AirPlay 2 switch, and "off" kept from an image that had one is
// dropped, so AirPlay does not stay silent.
func TestWithoutTheClassicReceiverThereIsNoAirPlay2Switch(t *testing.T) {
	onlyAirPlay2(t, "exec sleep 5")
	if Has2() {
		t.Error("an AirPlay 2 switch with nothing to turn it off for")
	}
	for _, e := range Get().Entities() {
		if e == Get().airplay2 {
			t.Error("the AirPlay 2 switch is offered to Home Assistant")
		}
	}
	wasAvahi := avahiPath
	t.Cleanup(func() { avahiPath = wasAvahi })
	avahiPath = nqptpPath // any file that is there
	if airplay, _ := Installed(); !airplay {
		t.Error("AirPlay is not offered with AirPlay 2 and avahi in the image")
	}
	if err := config.Set().Streaming().AirPlayClassic(true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := build().Run(ctx); err != nil {
		t.Fatal(err)
	}
	if config.Get().Streaming.AirPlayClassic {
		t.Error("the saved choice of a classic receiver that is not there was kept")
	}
	if why := airplay2Missing(); why == "AirPlay 2 is turned off" {
		t.Error(why)
	}
}

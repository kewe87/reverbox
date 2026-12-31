// Package crashreport has the device keep its crash reports (lib/crashreport) and says in Home
// Assistant how many there were in the last week. Nothing leaves the device by itself.
//
// Start and Stop are the daemon's own run, called by its command; the component makes the reports,
// ages them, and writes the date into the log every hour, which otherwise has only seconds since the
// start.
package crashreport

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/android/logd"
	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/internal/feature/diag"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/metrics"
	"github.com/HuskerMinion/techo5/echod/internal/layout"
	"github.com/HuskerMinion/techo5/echod/internal/lib/bootreason"
	"github.com/HuskerMinion/techo5/echod/internal/lib/crashreport"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// Paths and clocks, variables for the tests.
var (
	crashDir = crashreport.Dir
	logPath  = layout.LogPath
	bootLog  = layout.BootLog
	bootFile = "/proc/sys/kernel/random/boot_id"
	slotFile = "/run/techo5/slot"
	ntpSet   = "/run/techo5/ntp-set"

	// enabled is whether this device keeps reports: the Linux images, by the folder their boot
	// script keeps the daemon's files in.
	enabled = func() bool {
		if layout.OnAndroid() {
			return false
		}
		_, err := os.Stat(filepath.Dir(crashDir))
		return err == nil
	}
)

const (
	every     = time.Minute
	sweepGap  = 5 * time.Minute
	dateGap   = time.Hour
	dmesgWait = 3 * time.Second
	stateMax  = 250 // Home Assistant keeps 255 characters of a state
)

func uptime() time.Duration { return time.Duration(metrics.Uptime() * float64(time.Second)) }

func bootID() string {
	b, _ := os.ReadFile(bootFile)
	return strings.TrimSpace(string(b))
}

func dmesg() string {
	ctx, cancel := context.WithTimeout(context.Background(), dmesgWait)
	defer cancel()
	b, err := exec.CommandContext(ctx, "dmesg").Output()
	if err != nil {
		return ""
	}
	if len(b) > 64<<10 {
		b = b[len(b)-64<<10:]
	}
	return string(b)
}

func slot() (crashreport.SlotState, bool) {
	other, ok := update.OtherSlot()
	if !ok {
		return crashreport.SlotState{}, false
	}
	b, _ := os.ReadFile(slotFile)
	return crashreport.SlotState{Booted: strings.TrimSpace(string(b)), Other: other.Name, State: other.State,
		Release: other.Version}, true
}

var tracker atomic.Pointer[crashreport.Tracker]

// Start looks at how the run before ended and marks this one, before anything that could crash it. It
// only reads and writes small files, and nothing it cannot do stops the start.
func Start() {
	if !enabled() {
		return
	}
	reason, _ := bootreason.Last()
	t, f := crashreport.Begin(crashreport.Env{
		Dir: crashDir, LogPath: logPath, BootLog: bootLog, Version: layout.Version, PID: os.Getpid(),
		BootID: bootID(), BootReason: reason, Uptime: uptime(), Slot: slot, Dmesg: dmesg,
	})
	tracker.Store(t)
	if f != nil {
		if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
			slog.Warn("crash reports: a crash of the daemon will not be caught", "err", err)
		}
		f.Close() // the runtime keeps its own copy
	}
	// The daemon restarting the device itself ends the process where it stands.
	bootreason.BeforeReboot(t.Expected)
	restartOnOops()
}

// Stop marks this run as ended on purpose, or with err as ended by it.
func Stop(err error) {
	if t := tracker.Load(); t != nil {
		t.Stop(err)
	}
}

// Reports is the component.
type Reports struct {
	count *esphome.Sensor
	last  *esphome.TextSensor

	lang atomic.Pointer[string]
	got  chan func() crashreport.Incident

	store *crashreport.Store
}

var (
	once   sync.Once
	shared *Reports
)

func init() {
	// After diag, whose redactor the reports are cleaned with.
	component.Register(component.Network, Get(), component.Order(95))
}

// Get is the component.
func Get() *Reports {
	once.Do(func() {
		shared = newReports()
		safe.Recovered.Listen(shared.recovered)
		addons.Crashed.Listen(shared.addon)
		config.OnScreenLanguage(func(lang string) { shared.lang.Store(&lang) })
		component.Between.Listen(func(struct{}) { shared.name() })
	})
	return shared
}

func newReports() *Reports {
	r := &Reports{
		count: &esphome.Sensor{
			Base: esphome.Base{ObjectID: "crashes_7d", Icon: "mdi:alert-octagon-outline",
				Category: esphome.CategoryDiagnostic},
			StateClass: esphome.StateClassMeasurement,
		},
		last: &esphome.TextSensor{
			Base: esphome.Base{ObjectID: "last_crash", Icon: "mdi:alert-circle-outline",
				Category: esphome.CategoryDiagnostic},
		},
		got: make(chan func() crashreport.Incident, 32),
	}
	r.name()
	return r
}

// Name is the component's.
func (r *Reports) Name() string { return "crash reports" }

// Entities are the week's count and the latest crash.
func (r *Reports) Entities() []esphome.Entity {
	if layout.OnAndroid() {
		return nil
	}
	return []esphome.Entity{r.count, r.last}
}

// Restore names the entities in the device's language.
func (r *Reports) Restore(c config.Config) {
	r.lang.Store(&c.Screen.Language)
	r.name()
}

func (r *Reports) language() string {
	if l := r.lang.Load(); l != nil {
		return *l
	}
	return ""
}

// name gives the entities their names; only while nothing is connected, or before.
func (r *Reports) name() {
	r.count.Name = locale.Text(r.language(), "crash_count")
	r.last.Name = locale.Text(r.language(), "crash_last")
}

// send hands an incident to the loop without waiting; one too many at once is let go.
func (r *Reports) send(f func() crashreport.Incident) {
	select {
	case r.got <- f:
	default:
	}
}

func (r *Reports) recovered(p safe.Panic) {
	var lines []string
	for _, e := range logd.Recently(200) {
		lines = append(lines, e.Text)
	}
	r.send(func() crashreport.Incident {
		in := crashreport.Recovered(layout.Version, p.In, p.Value, p.Stack)
		in.Log = lines
		return in
	})
}

func (r *Reports) addon(c addons.Crash) {
	r.send(func() crashreport.Incident {
		return crashreport.AddonExit(c.ID, c.Version, c.Status, c.Pid, c.Log, dmesg())
	})
}

func (r *Reports) newStore() *crashreport.Store {
	return &crashreport.Store{
		Dir: crashDir, Boot: bootID(), Now: time.Now, Uptime: uptime,
		Synced: func() bool {
			_, err := os.Stat(ntpSet)
			return err == nil
		},
		Scrubber: func() func(string) string {
			red := diag.Redactor()
			return func(s string) string { return crashreport.Scrub(red, s) }
		},
	}
}

// Run makes the reports and keeps them.
func (r *Reports) Run(ctx context.Context) error {
	if !enabled() {
		<-ctx.Done()
		return nil
	}
	r.store = r.newStore()
	t := time.NewTicker(every)
	defer t.Stop()
	var swept, dated time.Duration
	for {
		if swept == 0 || uptime()-swept >= sweepGap {
			swept = uptime()
			r.store.Collect()
			r.store.Sweep()
		}
		// The date, once the clock is set and every hour after, so that the log's seconds can be
		// placed.
		if r.store.Synced() && (dated == 0 || uptime()-dated >= dateGap) {
			dated = uptime()
			slog.Info("date", "now", time.Now().Format("2006-01-02 15:04:05 -07:00"))
		}
		r.publish()
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		case f := <-r.got:
			r.add(f())
		}
	}
}

func (r *Reports) add(in crashreport.Incident) {
	if in.Memory == "" {
		in.Memory = crashreport.Memory(crashDir)
	}
	isNew, err := r.store.Add(in)
	switch {
	case err != nil:
		slog.Warn("crash reports: a report could not be written", "part", in.Part, "err", err)
	case isNew:
		slog.Warn("crash reports: a report was written", "part", in.Part, "kind", in.Kind)
	}
}

var kindKeys = map[string]string{
	crashreport.KindPanic:    "crash_panic",
	crashreport.KindFatal:    "crash_stopped",
	crashreport.KindSignal:   "crash_stopped",
	crashreport.KindKilled:   "crash_stopped",
	crashreport.KindExit:     "crash_stopped",
	crashreport.KindError:    "crash_stopped",
	crashreport.KindOOM:      "crash_memory",
	crashreport.KindWatchdog: "crash_hang",
	crashreport.KindKernel:   "crash_kernel",
	crashreport.KindFallback: "crash_fallback",
}

func (r *Reports) publish() {
	n, latest := r.store.Recent()
	r.count.Set(float32(n))
	r.last.Set(describe(r.language(), latest))
}

// describe is the latest crash in a line: the part, what happened in the device's language, and the
// reason as it was found.
func describe(lang string, latest *crashreport.Report) string {
	if latest == nil {
		return locale.Text(lang, "crash_none")
	}
	s := latest.Part + ": " + locale.Text(lang, kindKeys[latest.Kind]) + " (" + latest.Reason + ")"
	if r := []rune(s); len(r) > stateMax {
		s = string(r[:stateMax]) + "…"
	}
	return s
}

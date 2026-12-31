//go:build linux

package rescue

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// A device with a screen (the Echo Show 5 and 8) differs from the devices without one in what the rescue
// program may touch: there is no partition it writes. It writes into the slot store and userdata, both file
// systems, and nothing else. It has no boot image of its own to manage, no counters in misc and no light ring.
// What differs is here; Paths.Screen is nil everywhere else and then nothing in this file applies.

// SlotSet is how a board's store keeps its systems.
type SlotSet struct {
	Names  [2]string
	Active string // the file that names the slot the next boot takes
	Tries  int    // slotctl's TRIES
	Files  []string
}

// Screen is a board with a screen.
type Screen struct {
	Set SlotSet
	// RootfsKey is the name this board's root filesystem has in a release's manifest, and in its
	// etc/techo5/device.conf.
	RootfsKey string
	// KernelRelease and KernelBuild are the running kernel's (uname -r, and the number of uname -v), for a
	// board whose slots only start under the kernel they were made for; KernelRelease is "" for the others.
	KernelRelease, KernelBuild string
	// AP is the interface the device's own network is opened on.
	AP string
	// Remount makes the store writable or read-only again; nil where it always is writable.
	Remount func(rw bool) error
}

const (
	screenTries = 3 // slotctl's TRIES in this tree

	// rescueMarker is what `slotctl rescue` leaves in the store to ask for the rescue system.
	rescueMarker = "rescue"

	// apScript of the package has the Wi-Fi driver make the access point's interface.
	apScript = "rescue-ap-on"
)

var screenSlotFiles = []string{"sbin/init", "usr/local/bin/techo5", "etc/techo5/boot.sh", "etc/inittab"}

var errKernel = errors.New("rescue: the system is for another kernel than the one this device runs")

// ShowBoard is what is different on a screen board, by its code name.
func ShowBoard(board string, mainline bool) (*Screen, error) {
	switch board {
	case "athena":
		return &Screen{Set: SlotSet{Names: [2]string{"a", "b"}, Active: "active", Tries: screenTries, Files: screenSlotFiles},
			RootfsKey: "arm-athena", AP: "ap0"}, nil
	case "cronos", "checkers":
		if !mainline {
			return nil, errors.New("rescue: the Show 5 is only supported on the 6.18 kernel")
		}
		// The two generations differ in their parts, not in their store: each takes its own root filesystem only.
		return &Screen{Set: SlotSet{Names: [2]string{"618", "618b"}, Active: "active618", Tries: screenTries, Files: screenSlotFiles},
			RootfsKey: "arm-" + board + "618", AP: "ap0"}, nil
	}
	return nil, fmt.Errorf("rescue: no rescue system for %q", board)
}

// ShowPaths are a Show's paths below root, "/" on the device. No partition is named in them.
func ShowPaths(root, board string, screen *Screen) Paths {
	at := func(p string) string { return filepath.Join(root, p) }
	return Paths{
		Store:       at("/store"),
		Data:        at("/data"),
		Run:         at("/run/techo5-rescue"),
		Name:        at("/etc/techo5/rescue-name"),
		NetworkName: at("/etc/techo5/rescue-wifi-name"),
		Net:         at("/sys/class/net"),
		Resolv:      at("/etc/resolv.conf"),
		Input:       at("/dev/input"),
		InputClass:  at("/sys/class/input"),
		Logs: []string{at("/data/techo5-linux/rescue.log"), at("/run/techo5-rescue/start.log"),
			at("/sys/fs/pstore/console-ramoops-0"), at("/sys/fs/pstore/dmesg-ramoops-0")},
		Board:  board,
		Screen: screen,
	}
}

// slotSet is how this board keeps its slots.
func (p Paths) slotSet() SlotSet {
	if p.Screen != nil {
		return p.Screen.Set
	}
	return SlotSet{Names: [2]string{"a", "b"}, Active: "active", Tries: slotTries, Files: slotFiles}
}

// apName is the interface of the device's own network.
func (p Paths) apInterface() string {
	if p.Screen != nil {
		return p.Screen.AP
	}
	return ap
}

func (p Paths) rootfsKey() string {
	if p.Screen != nil {
		return p.Screen.RootfsKey
	}
	return update.RootfsKey()
}

// --- Keys in place of the action button.

const (
	keyVolumeDown = 114
	keyVolumeUp   = 115
)

// volumeKeys are what is pressed on a board without an action button: either volume key.
type volumeKeys struct{ g *Guard }

func (k volumeKeys) Presses(ctx context.Context) (<-chan time.Duration, error) {
	presses := make(chan time.Duration)
	var all []<-chan struct{}
	var err error
	for _, code := range []uint16{keyVolumeDown, keyVolumeUp} {
		done, e := k.g.listen(ctx, code, func(f *os.File) {
			for {
				held, ok := shortPress(f, code, longPress)
				if !ok {
					return
				}
				select {
				case presses <- held:
				case <-ctx.Done():
					return
				}
			}
		})
		if e != nil {
			err = e
			continue
		}
		all = append(all, done)
	}
	if len(all) == 0 {
		return nil, err
	}
	safe.Go("rescue keys", func() {
		for _, done := range all {
			<-done
		}
		close(presses)
	})
	return presses, nil
}

// pressed is a press of the button. Where there is a screen, one that lets nobody in, with nobody waiting
// and no network to reach the page over, asks for the device's own network: the way in when touch fails.
func (s *Server) pressed(held time.Duration) {
	if s.Press(held) || s.Guard.p.Screen == nil || s.waitingCount() > 0 {
		return
	}
	if state := s.Conn.Status().State; state != NetHome && state != NetAP {
		s.Conn.OpenAP()
	}
}

// SetScreenLanguage says which language was chosen on the device, 0 for English and 1 for German. The page
// follows it for a browser that picked none.
func (s *Server) SetScreenLanguage(lang int) {
	if lang == en || lang == de {
		s.screenLang.Store(int32(lang + 1))
	}
}

// Waiting is how many browsers wait to be let in, for the screen to ask about.
func (s *Server) Waiting() int { return s.waitingCount() }

// --- What the screen reads beside State. lang is 0 for English and 1 for German, the columns of words.

// Note is the sentence about how the last thing ended, or, while nothing did, why the device is here.
func (s *Server) Note(lang int) (text string, bad bool) {
	s.mu.Lock()
	n, why := s.note, s.Reason
	s.mu.Unlock()
	key := n.key
	if key == "" {
		key = string(why)
	}
	text, ok := s.Words(lang, key)
	if !ok {
		return "", false
	}
	return text, n.bad
}

// Words is the sentence for a key as a device with a screen says it, and whether there is one.
func (s *Server) Words(lang int, key string) (string, bool) {
	if _, ok := words[key]; !ok {
		return "", false
	}
	if w, ok := screenWords[key]; ok {
		return w[lang], true
	}
	return say(lang, key), true
}

// WaitingKey is the fingerprint of an uploaded key that waits to be confirmed, or "".
func (s *Server) WaitingKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	if s.waiting == nil {
		return ""
	}
	return fingerprint(s.waiting.key)
}

// Approved is whether somebody is let in right now.
func (s *Server) Approved() bool { return s.taken() }

// OwnName is what the device's own network is called.
func (s *Server) OwnName() string { return apName(s.Conn.Wifi, s.Conn.mac()) }

// OpenAP has the device open its own network, leaving the one it is on.
func (s *Server) OpenAP() { s.Conn.OpenAP() }

// noRing is the light on a board without one; its screen says what the ring would.
type noRing struct{}

func (noRing) Show(Light) {}
func (noRing) Flash()     {}

// --- The store, read-only between writes.

var writers struct {
	sync.Mutex
	n int
}

// Writable makes the store writable until the function it returns is called. Calls may overlap.
func (g *Guard) Writable() (done func()) {
	if g.p.Screen == nil || g.p.Screen.Remount == nil {
		return func() {}
	}
	writers.Lock()
	defer writers.Unlock()
	if writers.n == 0 {
		if err := g.p.Screen.Remount(true); err != nil {
			slog.Warn("rescue: the store could not be made writable", "err", err)
		}
	}
	writers.n++
	var once sync.Once
	return func() {
		once.Do(func() {
			writers.Lock()
			defer writers.Unlock()
			if writers.n--; writers.n == 0 {
				if err := g.p.Screen.Remount(false); err != nil {
					slog.Warn("rescue: the store stays writable", "err", err)
				}
			}
		})
	}
}

// --- Back to the system.

// screenAgain is Again on a screen board: the marker that asked for the rescue system goes, and the next start
// is the system's. Refused while no slot would be started, which would only lead back here.
func (g *Guard) screenAgain() error {
	slots, err := Slots(g.p)
	if err != nil {
		return fmt.Errorf("rescue: a normal start is not possible: %w", err)
	}
	if Startable(slots) {
		done := g.Writable()
		defer done()
		return g.Remove(rescueMarker)
	}
	return errors.New("rescue: a normal start is not possible: no system on the device would be started")
}

// Startable is whether a start would take one of the slots: a good one, or one with a try left.
func Startable(slots []Slot) bool {
	for _, s := range slots {
		if s.There && (s.State == "good" || strings.HasPrefix(s.State, "trial ") && s.State != "trial 0") {
			return true
		}
	}
	return false
}

// --- Whether a system can start here.

// fits reads a root filesystem's tarball and says whether this board would start it. It is asked before a slot
// is emptied for it: the rescue system installs no kernel, so a system for another one is refused.
func (s *Screen) fits(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%w: %w", errBoard, err)
	}
	wanted := map[string]bool{}
	for _, n := range s.Set.Files {
		wanted[n] = false
	}
	const conf, release, build = "etc/techo5/device.conf", "etc/techo5/kernel-release", "etc/techo5/kernel-build"
	wanted[conf] = false
	if s.KernelRelease != "" {
		wanted["lib/modules/"+s.KernelRelease+"/extra/mt76x8_wlan.ko"] = false
		wanted["lib/modules/"+s.KernelRelease+"/modules.dep"] = false
	}
	text := map[string]string{}
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %w", errBoard, err)
		}
		name, err := inTree(h.Name)
		if err != nil {
			return fmt.Errorf("%w: %w", errBoard, err)
		}
		if _, ok := wanted[name]; ok {
			wanted[name] = true
		}
		if name == conf || name == release || name == build {
			b, err := io.ReadAll(io.LimitReader(t, 4096))
			if err != nil {
				return fmt.Errorf("%w: %w", errBoard, err)
			}
			text[name] = string(b)
		}
	}
	key := false
	for _, line := range strings.Split(text[conf], "\n") {
		key = key || line == "T5_ROOTFS_KEY="+s.RootfsKey
	}
	if !key {
		return fmt.Errorf("%w: it is not an %s system", errBoard, s.RootfsKey)
	}
	if s.KernelRelease != "" {
		if got := strings.TrimSpace(text[release]); got != s.KernelRelease {
			return fmt.Errorf("%w: it needs %q, this device runs %q", errKernel, got, s.KernelRelease)
		}
		got, has := text[build]
		if got = strings.TrimSpace(got); has && got != s.KernelBuild || !has && s.KernelBuild != "" && s.KernelBuild != "1" {
			return fmt.Errorf("%w: it needs build #%s, this device runs #%s", errKernel, got, s.KernelBuild)
		}
	}
	for n, there := range wanted {
		if !there {
			return fmt.Errorf("%w: %s is missing", errBoard, n)
		}
	}
	return nil
}

// --- What the page says differently where there is a screen and no ring or action button.

var screenWords = map[string][2]string{
	"approve": {"Confirm on the device", "Am Gerät bestätigen"},
	"approve_text": {
		"To use this page, tap “Allow” on the device's screen, or press one of its volume keys once, briefly. You then have 15 minutes.",
		"Um diese Seite zu benutzen, tippe auf dem Bildschirm des Geräts auf „Erlauben“ oder drücke einmal kurz eine Lautstärketaste. Danach hast du 15 Minuten.",
	},
	"approve_now": {"This page is waiting for the device.", "Diese Seite wartet auf das Gerät."},
	"approve_taken": {
		"Another browser or window is approved right now, so the device approves no other. End the approval there, wait until it has run out, or pull the plug and start again.",
		"Gerade ist ein anderer Browser oder ein anderes Fenster freigegeben, deshalb gibt das Gerät kein weiteres frei. Beende dort die Freigabe, warte bis sie abgelaufen ist, oder zieh den Stecker und fang neu an.",
	},
	"approve_flash": {
		"If the screen says it is approved and your page stays closed, pull the plug and start again.",
		"Zeigt der Bildschirm „freigegeben“ und deine Seite bleibt zu: Stecker ziehen und neu anfangen.",
	},
	"approve_crowd": {
		"More than one device or window is waiting, so none is approved. Close this page everywhere else, then confirm again.",
		"Mehr als ein Gerät oder Fenster wartet, deshalb wird keines freigegeben. Schließe diese Seite überall sonst und bestätige dann noch einmal.",
	},
	"approve_no_button": {
		"The device cannot read its screen or its keys, so this page cannot be used.",
		"Das Gerät kann weder Bildschirm noch Tasten lesen, deshalb ist diese Seite nicht benutzbar.",
	},
	"approve_first": {
		"The approval has run out. Confirm on the device again.",
		"Die Freigabe ist abgelaufen. Bestätige noch einmal am Gerät.",
	},
	"approved": {"Approved on the device. Time left:", "Am Gerät freigegeben. Restzeit:"},
	"key_outside": {
		"A key somebody uploaded is waiting: confirming on the device now makes it count and opens no page. If you did not upload it, do not confirm; it is dropped by itself. Its fingerprint:",
		"Ein hochgeladener Schlüssel wartet: Eine Bestätigung am Gerät lässt ihn jetzt gelten und gibt keine Seite frei. Hast du ihn nicht selbst hochgeladen, bestätige nicht; er wird von selbst verworfen. Sein Fingerabdruck:",
	},
	"key_press": {"Confirm on the device", "Am Gerät bestätigen"},
	string(ReasonNoSystem): {
		"No system was found that can be started. Set up Wi-Fi, then tap “Reinstall firmware”.",
		"Kein startbares System gefunden. Richte WLAN ein und tippe dann auf „Firmware neu aufspielen“.",
	},
	// Until a release carries the Shows' systems, this is what "reinstall firmware" comes to.
	"err_none_here": {
		"The release has no firmware for this device yet. Nothing was changed. Try again later, or load the files with your phone.",
		"Diese Version enthält noch keine Firmware für dieses Gerät. Es wurde nichts verändert. Versuche es später erneut oder lade die Dateien mit dem Handy hoch.",
	},
	"key_press_text": {
		"Tap “Allow” on the device's screen, or press one of its volume keys once, briefly.",
		"Tippe auf dem Bildschirm des Geräts auf „Erlauben“ oder drücke einmal kurz eine Lautstärketaste.",
	},
	"key_press_busy": {
		"Something is running meanwhile. Confirm once it has finished: on the screen, or with a volume key.",
		"Gerade läuft etwas. Bestätige, wenn es fertig ist: auf dem Bildschirm oder mit einer Lautstärketaste.",
	},
	"key_press_warn": {
		"Confirm only if both fingerprints are the same. If they are not, do nothing: the key is forgotten by itself.",
		"Nur bestätigen, wenn beide Fingerabdrücke gleich sind. Wenn nicht, nichts tun: Der Schlüssel wird von selbst verworfen.",
	},
	"key_how": {
		"A file with the key in base64, or as PEM (PUBLIC KEY). Never upload the private key. A new key counts only after it was confirmed on the device, and takes the place of the one before.",
		"Eine Datei mit dem Schlüssel als base64 oder als PEM (PUBLIC KEY). Niemals den privaten Schlüssel hochladen. Ein neuer Schlüssel gilt erst nach der Bestätigung am Gerät und ersetzt den bisherigen.",
	},
	"key_expired": {
		"It was not confirmed in time. The key was not taken.",
		"Es wurde nicht rechtzeitig bestätigt. Der Schlüssel wurde nicht übernommen.",
	},
	"err_key_waiting": {
		"Another key is waiting to be confirmed. It has to be confirmed or lapse first. If its fingerprint is not yours, do not confirm it.",
		"Ein anderer Schlüssel wartet auf die Bestätigung. Er muss erst bestätigt werden oder verfallen. Ist es nicht dein Fingerabdruck, bestätige ihn nicht.",
	},
	"err_key_button": {
		"The device cannot read its screen or its keys, so a key cannot be confirmed. Nothing was changed.",
		"Das Gerät kann weder Bildschirm noch Tasten lesen, deshalb kann kein Schlüssel bestätigt werden. Es wurde nichts geändert.",
	},
	"browser": {
		"Did your phone open this page by itself? That window often cannot choose files. Open this address in your browser instead, and confirm on the device again:",
		"Hat dein Handy diese Seite von selbst geöffnet? Dieses Fenster kann oft keine Dateien auswählen. Öffne dann diese Adresse in deinem Browser und bestätige noch einmal am Gerät:",
	},
}

func init() {
	// Added here, so that the list of the other devices' words stays as it is.
	words["err_kernel"] = [2]string{
		"This firmware needs a newer system kernel than the one on the device. The rescue system cannot change that. Nothing was changed.",
		"Diese Firmware braucht einen anderen Systemkern als den auf dem Gerät. Das kann das Rettungssystem nicht ändern. Nichts wurde verändert.",
	}
}

//go:build linux

package rescue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"slices"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/redact"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
	"github.com/HuskerMinion/techo5/echod/internal/update"
)

// Actions is what can be done on a device in the rescue system, however it is asked for: by the web page
// (Server) today, and by the screen of a device that has one. Who may ask is the asker's business. What may be
// done is decided here: firmware only with a valid signature, the slot rules, one thing at a time.
//
// An action that is not taken on answers with a *Refused. One that takes longer than an answer may runs on by
// itself, and State says how it goes.
type Actions struct {
	Guard  *Guard
	Conn   *Connection
	Host   Host
	Log    *Log
	Ring   Indicator
	Reason Reason

	// Linger is how long a restart waits, so that whoever asked for it still gets the answer.
	Linger time.Duration
	now    func() time.Time

	// StallAfter is how long a download may bring nothing before it is given up, where there is a screen to say
	// so (0: only the downloader's own limits).
	StallAfter time.Duration

	clock  sync.Mutex // one question for the time at a time
	synced bool       // it was answered

	looking sync.Mutex // one look at the partitions at a time

	mu       sync.Mutex
	job      string // the key of what is running, or ""
	done     func() // gives the store's writability back when the job ends
	percent  int    // of a download, or -1
	writing  bool   // the job writes the boot image
	seen     *state // what the partitions held after the last change, or nil when that was not looked at
	changes  int    // how often that may have become wrong
	note     note
	staged   *Firmware
	offer    *Offer // a release from a link that has more than one file for this device
	netLight Light
	lit      Light         // what the ring shows while no key waits
	waiting  *waitingKey   // a key that does not count yet (ownkey.go)
	keyFor   time.Duration // how long it waits
	// pauseUntil is until when no new key waits, and keyNote what became of one while something ran.
	pauseUntil time.Time
	keyNote    note
	keyEnded   time.Time // when a key last stopped waiting for the button

	began, moved time.Time               // when the job began, and when its download last brought something
	cancel       context.CancelCauseFunc // ends the running job's download, or nil
}

// note is how the last thing ended: a key of the page's words, more of them as a list behind it, and an
// error's own text below.
type note struct {
	key, detail string
	after       string // text behind the sentence that is the same in every language
	print       string // the fingerprint of a key that now counts, with a button to remove it
	list        []string
	bad         bool
}

// Refused is why an action was not taken on: a key of the page's words, and for how long when it is only for a
// while.
type Refused struct {
	Why  string
	Wait time.Duration
}

func (r *Refused) Error() string { return "rescue: refused: " + r.Why }

func refused(why string) error { return &Refused{Why: why} }

// NewActions is what can be done on a device that is in the rescue system because of why.
func NewActions(g *Guard, c *Connection, h Host, l *Log, why Reason) *Actions {
	a := &Actions{
		Guard: g, Conn: c, Host: h, Log: l, Ring: &Ring{g: g}, Reason: why,
		Linger: time.Second, now: time.Now, percent: -1, keyFor: keyWait,
	}
	if g.p.Screen != nil {
		a.Ring = noRing{}
		a.StallAfter = stallAfter
	}
	c.Busy = func() bool { return a.running() != "" }
	c.Light = a.light
	c.Online = func() {
		a.comesBack()
		safe.Go("rescue clock", func() {
			_ = a.setClock(context.Background(), true) // and it is asked for again before a download
		})
	}
	return a
}

// comesBack leaves the mark that this system comes back by itself (comeback.go).
func (a *Actions) comesBack() {
	if err := a.Guard.markComesBack(); err != nil && !errors.Is(err, ErrNoStore) {
		slog.Warn("rescue: the device will not come here by itself", "err", err)
	}
}

// why is the reason as it stands now.
func (a *Actions) why() Reason {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Reason
}

// repaired has the page say that something was done about the reason, unless there is still nothing to start.
func (a *Actions) repaired() {
	if a.Guard.p.Screen == nil {
		if _, _, err := imageIn(a.Guard.p.Recovery); err != nil {
			return
		}
	}
	a.mu.Lock()
	a.Reason = ReasonFixed
	a.mu.Unlock()
	a.Guard.keepReason(ReasonFixed)
}

// --- What the device has.

// Overview is how the device stands.
type Overview struct {
	Why Reason
	Net NetStatus

	Image ImageState
	Slots []Slot
	// StoreErr is why the store of the systems cannot be read, or nil.
	StoreErr error

	OwnKey       string // the key of one's own that counts, or ""
	OwnKeyBroken bool   // something is kept in its place that is no key

	Job     string // what is running, or ""
	Percent int    // of a download, or -1
	// Running is how long the job has run. Cancelable is whether it can still be cancelled, which is only while
	// it downloads, and Quiet how long that download has brought nothing.
	Running, Quiet time.Duration
	Cancelable     bool

	Staged *Firmware // firmware that was checked and waits to be installed
	Offer  *Offer    // a release from a link that has more than one file for this device
}

// ImageState is what TECHO5's boot partition holds, and the image from before the last change.
type ImageState struct {
	Writing bool // it is being written right now, and nothing below says anything
	Err     error
	Trial   bool
	Sum     string
	PrevErr error
	PrevSum string
}

// Networks are the Wi-Fi networks in reach, the strongest first.
func (a *Actions) Networks() []Found { return a.Conn.Status().Found }

// State is how the device stands now.
func (a *Actions) State() Overview {
	st, writing := a.partitions()
	o := Overview{
		Why: a.why(), Net: a.Conn.Status(),
		Image: ImageState{Writing: writing, Err: st.imageErr, Trial: st.onTrial(), Sum: st.sum, PrevErr: st.prevErr, PrevSum: st.prevSum},
	}
	o.Slots, o.StoreErr = Slots(a.Guard.p)
	o.OwnKey, o.OwnKeyBroken = a.Guard.ownKey()
	a.mu.Lock()
	defer a.mu.Unlock()
	o.Job, o.Percent, o.Staged, o.Offer = a.job, a.percent, a.staged, a.offer
	if a.job != "" {
		o.Running = a.now().Sub(a.began)
	}
	if downloads(a.job) && a.cancel != nil {
		o.Cancelable, o.Quiet = true, a.now().Sub(a.moved)
	}
	return o
}

// partitions is what there is of the boot image and of the one before, and whether that is being written right
// now, when there is nothing to show. Every look reads both images whole, so one is enough until something here
// changes them.
func (a *Actions) partitions() (st state, writing bool) {
	a.looking.Lock()
	defer a.looking.Unlock()
	a.mu.Lock()
	have, writing, changes := a.seen, a.writing, a.changes
	a.mu.Unlock()
	if writing {
		return state{}, true
	}
	if have != nil {
		return *have, false
	}
	st = look(a.Guard.p)
	if !st.trial && a.Guard.p.Screen == nil {
		st.prev, st.prevSum, st.prevErr = PrevBoot(a.Guard.p)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.changes == changes {
		a.seen = &st
	}
	return st, a.writing
}

// writes says that the job writes the boot image from here on.
func (a *Actions) writes() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.writing, a.seen = true, nil
	a.changes++
}

// Report is the log for a problem report, with passwords and the names of networks taken out.
func (a *Actions) Report() string {
	st := look(a.Guard.p)
	head := fmt.Sprintf("reason: %s\nreturns: %d, tries: %d\nboot image: %q %s (%v), on trial: %v\n",
		a.why(), st.misc.Returns, st.misc.Tries, st.image.Name, st.sum, st.imageErr, st.trial)
	if slots, err := Slots(a.Guard.p); err == nil {
		for _, x := range slots {
			head += fmt.Sprintf("slot %s: %s, active: %v, %s\n", x.Name, x.State, x.Active, x.Release)
		}
	}
	parts := map[string]string{}
	if a.Guard.p.Screen == nil {
		parts["misc"] = crumbs(a.Guard.p.Misc)
	}
	return a.Log.Report(head, parts, a.Guard.p.Logs)
}

// --- The ring.

// light sets the ring to the network's state, unless something is running, which shows its own.
func (a *Actions) light(l Light) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.netLight = l
	if a.job == "" {
		a.show(l)
	}
}

// show is the ring's state from here on, and paint what is on it: a waiting key has its own, except while
// something is running, which says not to pull the plug. Both with a.mu held.
func (a *Actions) show(l Light) {
	a.lit = l
	a.paint()
}

func (a *Actions) paint() {
	if a.waiting != nil && a.job == "" {
		a.Ring.Show(LightKey)
		return
	}
	a.Ring.Show(a.lit)
}

// --- One thing at a time.

func (a *Actions) running() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.job
}

// begin takes the one place for something that changes the device, and says whether it was free.
func (a *Actions) begin(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != "" {
		return false
	}
	a.job, a.percent, a.note, a.keyNote = key, -1, note{}, note{}
	a.began, a.moved = a.now(), a.now()
	a.show(LightWork)
	a.done = a.Guard.Writable() // the store is read-only where nothing writes it
	return true
}

// end gives the place back and keeps how it went.
func (a *Actions) end(key string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	was := a.job
	if a.done != nil {
		a.done()
		a.done = nil
	}
	a.job, a.percent, a.writing, a.seen, a.cancel = "", -1, false, nil, nil
	a.changes++
	if errors.Is(err, errCancelled) { // asked for: nothing is wrong
		slog.Info("rescue: cancelled", "what", was)
		a.note = note{key: "cancelled"}
		a.show(a.netLight)
		return
	}
	if err != nil {
		text := redact.URLSecrets(err.Error())
		slog.Error("rescue: failed", "what", was, "err", text)
		a.note = note{key: failure(err, was), detail: text, bad: true}
		if gone, ok := err.(missing); ok {
			a.note = note{key: "err_missing", list: gone, bad: true}
		}
		a.show(LightFault)
		return
	}
	slog.Info("rescue: done", "what", was, "result", key)
	a.note = note{key: key}
	a.show(a.netLight)
}

// failure is the page's sentence for an error.
func failure(err error, what string) string {
	for _, k := range []struct {
		err error
		key string
	}{
		{errStalledDownload, "err_stalled"},
		{errManifest, "err_manifest"},
		{errFile, "err_file"},
		{errKernel, "err_kernel"},
		{errBoard, "err_board"},
		{errRoom, "err_room"},
		{ErrNoStore, "err_store"},
		{ErrReadBack, "err_readback"},
		{update.ErrClock, "err_clock"},
		{errUnsureDate, "err_unsure_date"},
		{update.ErrExpired, "err_expired"},
		{errNoImage, "err_image"},
		{errLink, "err_link_bad"},
		{errRedirect, "err_link_redirect"},
		{errAddress, "err_link_address"},
		{errCertTime, "err_link_time"},
		{errCert, "err_link_cert"},
		{errNoRelease, "err_link_none"},
		{errNoneHere, "err_none_here"},
		{errReach, "err_link_reach"},
		{errTwice, "err_twice"},
	} {
		if errors.Is(err, k.err) {
			if k.err == errReach && what == "fetch" {
				return "err_reach" // there is no link to check
			}
			return k.key
		}
	}
	return "err_" + what
}

// --- A download can be given up; what writes cannot.

// stallAfter is StallAfter on a device with a screen. The downloader tries a dead connection again after two
// minutes, so this leaves it two tries.
const stallAfter = 5 * time.Minute

var (
	errCancelled       = errors.New("rescue: the download was cancelled")
	errStalledDownload = errors.New("rescue: the download brought nothing for too long")
)

// downloads is whether a job of this kind only loads, so that nothing on the device changes while it runs.
func downloads(job string) bool { return job == "fetch" || job == "link" }

// Cancel gives up the running download. Refused once something is being written.
func (a *Actions) Cancel() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !downloads(a.job) || a.cancel == nil {
		return refused("err_gone")
	}
	a.cancel(errCancelled)
	return nil
}

// watch gives up a download that has brought nothing for StallAfter.
func (a *Actions) watch(ctx context.Context, cancel context.CancelCauseFunc) {
	t := time.NewTicker(max(a.StallAfter/20, time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		a.mu.Lock()
		if downloads(a.job) && a.now().Sub(a.moved) >= a.StallAfter {
			cancel(errStalledDownload)
		}
		a.mu.Unlock()
	}
}

// run does something that takes longer than an answer may.
func (a *Actions) run(key string, f func(ctx context.Context) (string, error)) error {
	if !a.begin(key) {
		return refused("busy")
	}
	// Not an answer's context: a phone that leaves the page must not stop a write halfway. Only a download is
	// ever cancelled.
	ctx, cancel := context.WithCancelCause(context.Background())
	if downloads(key) {
		a.mu.Lock()
		a.cancel = cancel
		a.mu.Unlock()
		if a.StallAfter > 0 {
			safe.Go("rescue watch "+key, func() { a.watch(ctx, cancel) })
		}
	}
	safe.Go("rescue "+key, func() {
		defer cancel(nil)
		done, err := "", errors.New("rescue: it stopped halfway")
		defer func() { a.end(done, err) }()
		done, err = f(ctx)
		if cause := context.Cause(ctx); err != nil && (errors.Is(cause, errCancelled) || errors.Is(cause, errStalledDownload)) {
			err = cause
		}
	})
	return nil
}

// --- What can be done.

// Join has the device join a network a person gave. It is kept only once it was joined.
func (a *Actions) Join(n Network) error {
	if err := n.check(); err != nil {
		return refused("err_wifi")
	}
	if a.running() != "" { // it would lose its download or its upload
		return refused("busy")
	}
	// Without a password only one the search saw as open: a field left empty by mistake would take the device
	// off its network for nothing.
	if n.Password == "" && !slices.ContainsFunc(a.Networks(), func(f Found) bool { return f.Open && f.SSID == n.SSID }) {
		return refused("err_open")
	}
	if err := a.Conn.Join(n); err != nil {
		return refused("busy")
	}
	return nil
}

// Upload takes a release's manifest, its signature and one file it names (Guard.receive) and has it wait to be
// installed. An error that is no *Refused is how that went, which State says as well.
func (a *Actions) Upload(parts *multipart.Reader) (err error) {
	if !a.begin("upload") {
		return refused("busy")
	}
	err = errors.New("rescue: it stopped halfway")
	defer func() { a.end("staged", err) }()
	a.drop()
	var fw Firmware
	if fw, err = a.Guard.receive(parts); err == nil {
		a.mu.Lock()
		a.staged = &fw
		a.mu.Unlock()
	}
	return err
}

// drop forgets firmware that was waiting, and a release that was offered.
func (a *Actions) drop() {
	a.mu.Lock()
	fw := a.staged
	a.staged, a.offer = nil, nil
	a.mu.Unlock()
	if fw != nil {
		a.Guard.Unstage(fw.file)
	}
}

// epoch is a clock that was never set: the device has none that runs without power.
const epoch = 2025

// Fetch loads the newest system or boot image (KindSystem, KindBoot) and has it wait to be installed.
func (a *Actions) Fetch(kind string) error {
	if kind != KindSystem && kind != KindBoot {
		return refused("err_fetch")
	}
	return a.run("fetch", func(ctx context.Context) (string, error) {
		fw, err := a.newest(ctx, kind)
		if err == nil && ctx.Err() != nil { // cancelled as the last bytes arrived
			a.Guard.Unstage(fw.file)
			err = context.Cause(ctx)
		}
		return a.stage(fw, err)
	})
}

// Renew loads the newest system or boot image and installs it in one go: for somebody who only wants the device
// to work again. A version older than the one there waits to be asked about, as after Fetch.
func (a *Actions) Renew(kind string) error {
	if kind != KindSystem && kind != KindBoot {
		return refused("err_fetch")
	}
	return a.run("fetch", func(ctx context.Context) (string, error) {
		fw, err := a.newest(ctx, kind)
		if err != nil || fw.Older {
			return a.stage(fw, err)
		}
		a.mu.Lock()
		if ctx.Err() != nil { // cancelled before anything was written
			a.mu.Unlock()
			a.Guard.Unstage(fw.file)
			return "", context.Cause(ctx)
		}
		a.job, a.percent, a.cancel = "install", -1, nil // from here on it is that, and fails as that
		a.began = a.now()
		a.mu.Unlock()
		return a.write(context.WithoutCancel(ctx), &fw)
	})
}

// newest loads the newest release's image of kind, checked and ready to install.
func (a *Actions) newest(ctx context.Context, kind string) (Firmware, error) {
	a.drop()
	unsure := a.setClock(ctx, false)
	fw, err := a.Guard.Fetch(ctx, kind, a.progress)
	if errors.Is(err, update.ErrExpired) && unsure != nil {
		err = fmt.Errorf("%w: %w: %w", errUnsureDate, unsure, err)
	}
	return fw, err
}

// errUnsureDate is a release past its date by a clock nobody confirmed.
var errUnsureDate = errors.New("rescue: the release is past its date, or the clock is wrong")

// setClock asks for the time, without which no certificate and no release's date can be checked. The device's
// clock says nothing by itself: without power it stands still, at whatever it was. Once a time server has
// answered it is asked again only when that is said, for another network. The error is that none answered.
func (a *Actions) setClock(ctx context.Context, again bool) error {
	a.clock.Lock()
	defer a.clock.Unlock()
	if a.synced && !again {
		return nil
	}
	patience := 30 * time.Second
	if a.now().Year() >= epoch && !again {
		patience = 10 * time.Second // it may well be right, and somebody waits
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	if _, err := a.Host.Run(ctx, "ntpd", "-n", "-q", "-p", "pool.ntp.org"); err != nil {
		slog.Warn("rescue: the clock could not be set", "err", err)
		return err
	}
	a.synced = true
	return nil
}

func (a *Actions) progress(p float32) {
	a.mu.Lock()
	a.percent, a.moved = int(p*100), a.now()
	a.mu.Unlock()
}

// stage has firmware that was loaded wait to be installed.
func (a *Actions) stage(fw Firmware, err error) (string, error) {
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.staged = &fw
	a.mu.Unlock()
	return "staged", nil
}

// Link loads a release from an address: at once when it has one file for this device, and otherwise once it
// was said which (TakeOffer).
func (a *Actions) Link(link string) error {
	if _, _, err := manifestAt(link); err != nil {
		return refused("err_link_bad")
	}
	if a.Conn.Status().State == NetAP {
		return refused("fetch_offline")
	}
	return a.run("link", func(ctx context.Context) (string, error) {
		a.drop()
		_ = a.setClock(ctx, false)
		if a.now().Year() < epoch {
			return "", update.ErrClock
		}
		o, err := a.Guard.Look(ctx, link)
		if err != nil {
			return "", err
		}
		if len(o.Kinds) == 1 {
			return a.stage(a.Guard.TakeOffer(ctx, o, o.Kinds[0], a.progress))
		}
		a.mu.Lock()
		a.offer = &o
		a.mu.Unlock()
		return "offered", nil
	})
}

// TakeOffer loads the file of the offered release that was chosen. sum is that of the release that was shown:
// another one may have been looked at since.
func (a *Actions) TakeOffer(sum, kind string) error {
	a.mu.Lock()
	o := a.offer
	a.mu.Unlock()
	if o == nil || sum != o.Sum || !slices.Contains(o.Kinds, kind) {
		return refused("err_gone")
	}
	return a.run("link", func(ctx context.Context) (string, error) {
		done, err := a.stage(a.Guard.TakeOffer(ctx, *o, kind, a.progress))
		if err == nil { // or it can be tried again
			a.mu.Lock()
			a.offer = nil
			a.mu.Unlock()
		}
		return done, err
	})
}

// Install writes the firmware that waits. sum is that of the one that was shown, so nothing else than what was
// looked at is installed.
func (a *Actions) Install(sum string) error {
	a.mu.Lock()
	fw := a.staged
	a.mu.Unlock()
	if fw == nil || sum != fw.Sum {
		return refused("err_gone")
	}
	return a.run("install", func(ctx context.Context) (string, error) { return a.write(ctx, fw) })
}

// write installs firmware that was checked, as the job that runs.
func (a *Actions) write(ctx context.Context, fw *Firmware) (string, error) {
	a.mu.Lock()
	a.staged = nil
	a.mu.Unlock()
	if fw.Kind == KindBoot {
		a.writes()
	}
	slog.Info("rescue: installing", "kind", fw.Kind, "version", fw.Version, "sha256", fw.Sum)
	done, err := a.Guard.Install(ctx, *fw)
	if errors.Is(err, errKeyGone) { // it is not to be tried again
		a.Guard.Unstage(fw.file)
		return "", err
	}
	if err != nil { // its file is still there
		a.mu.Lock()
		a.staged = fw
		a.mu.Unlock()
		return "", err
	}
	a.repaired()
	return done, nil
}

// Discard forgets the firmware that waits.
func (a *Actions) Discard() error {
	if a.running() != "" {
		return refused("busy")
	}
	a.drop()
	a.mu.Lock()
	a.note = note{}
	a.mu.Unlock()
	return nil
}

// RestoreBoot puts the boot image from before the last change back.
func (a *Actions) RestoreBoot() error {
	if a.Guard.p.Screen != nil {
		return refused("err_restore")
	}
	return a.run("restore", func(context.Context) (string, error) {
		a.writes()
		if err := a.Guard.RestoreBoot(); err != nil {
			return "", err
		}
		a.repaired()
		return "done_restore", nil
	})
}

// SwitchSlot has the system in slot start next.
func (a *Actions) SwitchSlot(slot string) error {
	return a.run("slot", func(context.Context) (string, error) {
		if err := a.Guard.Switch(slot); err != nil {
			return "", err
		}
		a.repaired()
		return "done_slot", nil
	})
}

// Restart hands the device back to TECHO5 with all its tries. The restart follows after Linger.
func (a *Actions) Restart() error {
	if !a.begin("restart") {
		return refused("busy")
	}
	if err := a.Guard.Again(); err != nil {
		a.end("", err)
		return err
	}
	slog.Info("rescue: restarting into TECHO5")
	safe.Go("rescue restart", func() {
		time.Sleep(a.Linger)
		a.end("restarting", a.Host.Restart())
	})
	return nil
}

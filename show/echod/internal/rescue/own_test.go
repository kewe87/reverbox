//go:build linux

package rescue

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// overOwn is another browser at the same page, on the device's own network. v.leave closes that network.
func (v *visit) overOwn() *visit {
	v.t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		v.t.Fatal(err)
	}
	n := *v
	n.leave = v.s.serveOwn(l)
	v.t.Cleanup(n.leave)
	jar, err := cookiejar.New(nil)
	if err != nil {
		v.t.Fatal(err)
	}
	n.url, n.c = "http://"+l.Addr().String(), &http.Client{Jar: jar}
	return &n
}

// with sends a session of another browser's instead of its own.
func with(session string) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: cookieName, Value: session}) }
}

// bare is the same place without the browser's cookies.
func (v *visit) bare() *visit {
	n := *v
	n.c = &http.Client{Transport: v.c.Transport}
	return &n
}

// gated is whether a page is the one before the button.
func gated(page string) bool {
	return strings.Contains(page, esc(say(en, "approve_text"))) && !strings.Contains(page, `name="token"`)
}

// The device's own network is open, so the button counts there as it does on a known one.
func TestOwnNetworkNeedsTheButtonToo(t *testing.T) {
	g := device(t)
	home := visitor(t, g)
	own := home.overOwn()
	if b := home.get("/"); !gated(b) {
		t.Error("a known network has the page without the button")
	}
	if b := own.get("/"); !gated(b) {
		t.Error("the device's own network has the page without the button")
	}
	if code, _ := own.post("/slot", url.Values{"token": {"x"}, "slot": {"b"}}); code != http.StatusUnauthorized {
		t.Errorf("a change before the button: %d", code)
	}
	// Two are waiting now, one on each way: neither is let in.
	home.get("/")
	own.get("/")
	if own.s.Press(0) {
		t.Fatal("the button approved one of two")
	}
}

// Before the button no address tells anything about the device, and the addresses a phone looks for the
// internet with lead to the page.
func TestNothingBeforeTheButton(t *testing.T) {
	g := setup{prev: true, trial: "sum"}.device(t)
	home := Network{"Example Home", sampleKey(1)}
	put(t, filepath.Join(g.p.Data, dataWifi), []byte(configFor("/run/wpa", savedOf(home))))
	v := visitor(t, g)
	v.s.Conn.known()
	v.s.Conn.update(func(n *NetStatus) {
		n.State, n.SSID, n.Address, n.Found = NetHome, home.SSID, "192.0.2.20", []Found{{SSID: "Example Cafe"}}
	})
	v.s.note = note{key: "done_slot"}
	told := []string{home.SSID, "Example Cafe", "192.0.2.20", "v1.0.10", short(sum(oldImage)), esc(say(en, "done_slot")), esc(say(en, "why_tries"))}
	at := v.overOwn()
	for _, path := range []string{"/", "/log", "/nacl.js", "/seal.js", "/slot", "/wifi", "/?lang=de", "/anything", "/generate_204", "/gen_204",
		"/hotspot-detect.html", "/library/test/success.html", "/connecttest.txt", "/ncsi.txt", "/redirect", "/canonical.html"} {
		for name, b := range map[string]*visit{"a known network": v, "the own network": at} {
			page := b.get(path)
			for _, secret := range told {
				if strings.Contains(page, secret) {
					t.Errorf("%s, %s: it tells %q", name, path, secret)
				}
			}
		}
	}
	// Android, iOS and Windows: by their own names, every one of which leads to the device, and is sent on to
	// the page. That is what has a phone show it as the network's sign-in page.
	plain := at.bare()
	plain.c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for host, path := range map[string]string{
		"connectivitycheck.gstatic.com": "/generate_204", "clients3.google.com": "/generate_204",
		"captive.apple.com": "/hotspot-detect.html", "www.apple.com": "/library/test/success.html",
		"www.msftconnecttest.com": "/connecttest.txt", "www.msftncsi.com": "/ncsi.txt",
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, plain.url+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := plain.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != plain.url+"/" {
			t.Errorf("%s: %d to %q", host, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}

// One waiting browser is let in by one press, for a quarter of an hour. Two or more waiting, a held button and
// a press before anybody waits let nobody in.
func TestButton(t *testing.T) {
	g := device(t)
	v := visitor(t, g)
	now := time.Now()
	var mu sync.Mutex
	v.s.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	pass := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	other := v.bare()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	other.c = &http.Client{Jar: jar}
	open := func(b *visit) bool { return approved(b.get("/")) }

	// Too early: nobody waits yet, and then somebody whose browser has not come back with its cookie.
	if v.s.Press(0) {
		t.Error("a press with nobody there approved somebody")
	}
	if b := v.get("/"); !strings.Contains(b, `content="1;url=/"`) || !strings.Contains(b, esc(say(en, "approve_moment"))) {
		t.Error("the first look does not come back at once")
	}
	if v.s.Press(0) {
		t.Error("a browser that has not come back was approved")
	}
	// Down before it was waiting: the press began a second ago.
	pass(time.Second)
	if b := v.get("/"); !strings.Contains(b, `content="3;url=/"`) || !strings.Contains(b, esc(say(en, "approve_now"))) {
		t.Error("the page does not say that it waits")
	}
	pass(time.Millisecond)
	if v.s.Press(time.Second) || open(v) {
		t.Error("a button that was down before was taken")
	}

	// Two are waiting: neither, and the page says so.
	other.get("/")
	pass(time.Second)
	if b := other.get("/"); !strings.Contains(b, esc(say(en, "approve_crowd"))) {
		t.Error("the page does not say that two are waiting")
	}
	v.get("/")
	pass(time.Second)
	if v.s.Press(0) || open(v) || open(other) {
		t.Fatal("one of two waiting was approved")
	}

	// The other one is closed: it stops waiting, and the next press is for the one that is left.
	for range 4 {
		pass(3 * time.Second)
		v.get("/")
	}
	pass(time.Second)
	if !v.s.Press(100 * time.Millisecond) {
		t.Fatal("the one that waits was not approved")
	}
	if !open(v) || open(other) {
		t.Fatal("not the one that waited is in")
	}
	token := v.token()
	pass(approvedFor - time.Second)
	if !open(v) {
		t.Error("the approval ended too early")
	}
	pass(2 * time.Second)
	if open(v) {
		t.Error("the approval goes on after a quarter of an hour")
	}
	if code, b := v.post("/slot", url.Values{"token": {token}, "slot": {"b"}}); code != http.StatusUnauthorized || !strings.Contains(b, esc(say(en, "approve_first"))) {
		t.Errorf("a change after it ran out: %d", code)
	}

	// While one is approved, the button lets no other in, and the page of the one waiting says why.
	for range 2 {
		pass(time.Second)
		v.get("/")
	}
	pass(time.Second)
	if !v.s.Press(0) {
		t.Fatal("not approved again")
	}
	for range 4 {
		other.get("/")
		pass(time.Second)
	}
	if b := other.get("/"); !strings.Contains(b, esc(say(en, "approve_taken"))) || !strings.Contains(b, esc(say(en, "approve_flash"))) {
		t.Error("the page does not say why the button does nothing for it")
	}
	pass(time.Second)
	if v.s.Press(0) || open(other) || !open(v) {
		t.Fatal("another was let in while one is approved")
	}

	// Once that approval has ended, the next press is for the one that waits.
	v.post("/logout", url.Values{"token": {v.token()}})
	other.get("/")
	pass(time.Second)
	other.get("/")
	pass(time.Second)
	if !v.s.Press(0) || !open(other) {
		t.Fatal("the next press approves nobody")
	}

	// A device that went to another network ends the approval: its browser may not find it there.
	v.s.Conn.Moved()
	if open(other) {
		t.Error("the approval survived the change of network")
	}
}

// What holds the device on its own network is an approval or a page that was opened of late: a browser that only
// goes on loading it does not for longer than that.
func TestWhoHoldsTheOwnNetwork(t *testing.T) {
	v := visitor(t, device(t))
	at := &clock{}
	v.s.now = at.now
	if v.s.Conn.Used() {
		t.Fatal("used before anybody came")
	}
	v.get("/")
	if v.s.Conn.Used() {
		t.Error("a look for the internet, which keeps no cookie, holds it")
	}
	v.get("/")
	if !v.s.Conn.Used() {
		t.Error("a page that was just opened does not hold it")
	}
	for range int(approvedFor / (5 * time.Second)) {
		at.pass(5 * time.Second)
		v.get("/")
	}
	if v.s.Conn.Used() {
		t.Error("a page left open holds it for ever")
	}
	if !v.s.Press(0) || !v.s.Conn.Used() {
		t.Error("an approved browser does not hold it")
	}
	at.pass(approvedFor)
	if v.s.Conn.Used() {
		t.Error("an approval that ran out holds it")
	}
}

// The device's button, as it is read: a short press counts once it is let go; a held one, one that was down
// already, and a repeat do not.
func TestActionButtonPresses(t *testing.T) {
	g := device(t)
	b := inputs(t, g.p)
	const long = 200 * time.Millisecond
	presses, err := actionButton{g: g, long: long}.Presses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	none := func(what string) {
		t.Helper()
		b.read()
		select {
		case held := <-presses:
			t.Errorf("%s counts, held %v", what, held)
		case <-time.After(50 * time.Millisecond):
		}
	}
	b.send(1, evKey, keyAction, 2)
	b.send(1, evKey, keyAction, 0)
	none("a key that was down already")
	b.send(1, evKey, keyAction, 1)
	b.read()
	time.Sleep(long + 100*time.Millisecond)
	b.send(1, evKey, keyAction, 2)
	b.send(1, evKey, keyAction, 0)
	none("a held key")
	b.send(1, evKey, 115, 1)
	b.send(1, evKey, 115, 0)
	none("another key")
	b.send(1, evKey, keyAction, 1)
	none("a key that is still down")
	b.send(1, evKey, keyAction, 0)
	select {
	case held := <-presses:
		if held > long {
			t.Errorf("held %v", held)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a short press does not count")
	}
}

// Without a button that can be read nobody gets in, and the page says why.
func TestNoButtonNoPage(t *testing.T) {
	v := visitor(t, device(t))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); v.s.watchButton(ctx) }()
	waitFor(t, "the button to be looked for", v.s.buttonMissing)
	cancel()
	<-done
	if b := v.get("/"); !strings.Contains(b, esc(say(en, "approve_no_button"))) {
		t.Error("the page does not say that the button cannot be read")
	}
}

// Session, token, Origin and Host count on the device's own network as on any other.
func TestOwnNetworkKeepsItsGuards(t *testing.T) {
	g := setup{prev: true, trial: "sum"}.device(t)
	m, sig := testSigner(t).release(t, "v1.0.20", nil, newImage)
	own := visitor(t, g).overOwn()
	own.signIn()
	token := own.token()
	before := print(t, g)
	form := url.Values{"token": {token}, "slot": {"b"}, "kind": {KindBoot}, "ssid": {"x"}}
	wrong := url.Values{"token": {"x"}, "slot": {"b"}, "kind": {KindBoot}, "ssid": {"x"}}
	for _, path := range changes {
		send := func(v *visit, form url.Values, change func(*http.Request)) (int, string) {
			switch path {
			case "/upload":
				return v.sendAs(change, form.Get("token"), m, sig, newImage)
			case "/key":
				return v.sendKeyAs(change, form.Get("token"), []byte(sampleOwnKey))
			}
			return v.do(http.MethodPost, path, formType, strings.NewReader(form.Encode()), change)
		}
		if code, b := send(own.bare(), form, nil); code != http.StatusUnauthorized || !strings.Contains(b, esc(say(en, "approve_first"))) {
			t.Errorf("%s without a session: %d", path, code)
		}
		if code, _ := send(own, wrong, nil); code != http.StatusForbidden {
			t.Errorf("%s with a wrong token: %d", path, code)
		}
		if code, _ := send(own, form, func(r *http.Request) { r.Header.Set("Origin", "http://example.com") }); code != http.StatusForbidden {
			t.Errorf("%s from another origin: %d", path, code)
		}
		if code, _ := send(own, form, func(r *http.Request) { r.Header.Del("Origin") }); code != http.StatusForbidden {
			t.Errorf("%s from nowhere: %d", path, code)
		}
		if code, _ := send(own, form, func(r *http.Request) {
			r.Host = "example.com"
			r.Header.Set("Origin", "http://example.com")
		}); code != http.StatusForbidden {
			t.Errorf("%s under another name: %d", path, code)
		}
	}
	own.idle()
	if print(t, g) != before || own.air.restarts != 0 {
		t.Error("something changed")
	}

	// Another name leads to the address and starts no session.
	had, plain := own.sessions(), own.bare()
	plain.c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if code, b := plain.do(http.MethodGet, "/", "", nil, func(r *http.Request) { r.Host = "example.com" }); code != http.StatusFound || strings.Contains(b, "token") || own.sessions() != had {
		t.Errorf("another name: %d", code)
	}
}

// A session is good for the way it was made and no other, and one of the device's own network ends with it.
func TestSessionsStayOnTheirNetwork(t *testing.T) {
	g := device(t)
	home := visitor(t, g)
	home.grant()
	own := home.overOwn()
	own.grant()
	ownToken, homeToken := own.token(), home.token()
	before := print(t, g)
	try := func(name string, at *visit, session, token string) {
		t.Helper()
		form := url.Values{"token": {token}, "slot": {"b"}}
		if code, _ := at.bare().do(http.MethodPost, "/slot", formType, strings.NewReader(form.Encode()), with(session)); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, code)
		}
		at.idle()
		if print(t, g) != before {
			t.Errorf("%s: something changed", name)
		}
	}
	first := own.cookie()
	try("the own network's session on a known one", home, first, ownToken)
	if _, b := home.bare().do(http.MethodGet, "/", "", nil, with(first)); !gated(b) {
		t.Error("the own network's session opens the page on a known one")
	}
	try("a known network's session on the own one", own, home.cookie(), homeToken)
	if own.token() != ownToken || home.token() != homeToken {
		t.Error("a session was lost over it")
	}

	own.leave()
	if _, err := own.c.Get(own.url); err == nil {
		t.Error("the page is still on the network that closed")
	}
	try("a session of the network that closed", home, first, ownToken)
	try("a session of the network that closed, on the next", home.overOwn(), first, ownToken)
	if home.token() != homeToken {
		t.Error("the known network's session ended as well")
	}
}

// A phone that looks at the page over and over without a cookie pushes out neither the approved session nor one
// that is waiting, and there are never more than so many.
func TestManySessions(t *testing.T) {
	home := visitor(t, device(t))
	begun, asked := time.Now(), atomic.Int64{}
	home.s.now = func() time.Time { return begun.Add(time.Duration(asked.Add(1)) * time.Millisecond) }
	home.signIn()
	homeToken := home.token()
	own := home.overOwn()
	own.get("/")
	own.get("/")
	waiting := own.cookie()
	for range 3 * maxSessions {
		own.bare().get("/")
	}
	if home.token() != homeToken {
		t.Error("the approved session is gone")
	}
	own.get("/")
	if own.cookie() != waiting || own.s.waitingCount() != 1 {
		t.Error("the waiting session is gone, or a bare look counts as waiting")
	}
	if n := home.sessions(); n != maxSessions {
		t.Errorf("%d sessions", n)
	}
}

// sessions is how many the page keeps.
func (v *visit) sessions() int {
	v.s.smu.Lock()
	defer v.s.smu.Unlock()
	return len(v.s.sessions)
}

// The page is on the device's own network for as long as that is open, and without it the network opens still.
func TestOwnNetworkHasThePage(t *testing.T) {
	home := Network{"Example Home", sampleKey(1)}
	c, a, out := wifiDevice(t, home)
	steps := make(chan string, 9)
	c.Page = func(context.Context) (func(), error) {
		if c.Status().State == NetAP {
			t.Error("the network was open before the page was there")
		}
		steps <- "up"
		return func() { steps <- "down " + strconv.FormatBool(a.tellable()) }, nil
	}
	start(t, c)
	waitFor(t, "the device's own network", netIs(c, NetAP))
	a.add(home)
	waitFor(t, "the known network", netIs(c, NetHome))
	if up, down := <-steps, <-steps; up != "up" || down != "down true" {
		t.Errorf("the page went %q, %q", up, down)
	}
	logged := func(text string) bool {
		c.Log.mu.Lock()
		defer c.Log.mu.Unlock()
		return strings.Contains(out.String(), text)
	}
	if logged("no listener of its own") {
		t.Error("it logged a failure")
	}

	c, _, out = wifiDevice(t)
	c.Page = func(context.Context) (func(), error) { return nil, errors.New("no such device") }
	start(t, c)
	waitFor(t, "the device's own network", netIs(c, NetAP))
	if !logged("no such device") {
		t.Error("the log does not say so")
	}
}

// tellable is whether the access point is up.
func (a *air) tellable() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running["wpa_supplicant "+ap] != nil
}

// place is a machine with a network of its own: a thread in another network namespace.
type place chan func()

func newPlace(t *testing.T) (place, int) {
	t.Helper()
	p, ready := make(place), make(chan error)
	tid := 0
	go func() {
		runtime.LockOSThread() // and never unlocked: the thread ends with this
		tid = unix.Gettid()
		err := unix.Unshare(unix.CLONE_NEWNET)
		ready <- err
		if err != nil {
			return
		}
		for f := range p {
			f()
		}
	}()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(p) })
	return p, tid
}

func (p place) do(f func()) {
	done := make(chan struct{})
	p <- func() { defer close(done); f() }
	<-done
}

// ip runs one ip command for each line.
func ip(t *testing.T, lines string) {
	t.Helper()
	for line := range strings.Lines(lines) {
		if f := strings.Fields(line); len(f) > 0 {
			if out, err := exec.Command("ip", f...).CombinedOutput(); err != nil {
				t.Errorf("ip %s: %v: %s", strings.TrimSpace(line), err, out)
			}
		}
	}
}

// client is a browser in that place, for the page at an address, sending from another if there is one.
func (p place) client(t *testing.T, v *visit, address, from string) *visit {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	if from != "" {
		d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(from)}
	}
	n := *v
	n.url = "http://" + address
	n.c = &http.Client{Jar: jar, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (c net.Conn, err error) {
			p.do(func() { c, err = d.DialContext(ctx, "tcp4", addr) })
			return c, err
		},
	}}
	return &n
}

const inNamespace = "RESCUE_TEST_IN_NAMESPACE"

// TestOnlyTheInterfaceCounts runs the whole program with the device's two interfaces, a phone on its own
// network and a computer on the other one, each a network namespace. The computer sends to the page's address
// on the device's own network, also from an address of that network, and the phone's approval is worth nothing
// there.
func TestOnlyTheInterfaceCounts(t *testing.T) {
	if os.Getenv(inNamespace) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestOnlyTheInterfaceCounts$", "-test.v")
		cmd.Env = append(os.Environ(), inNamespace+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
			UidMappings: []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}},
		}
		out, err := cmd.CombinedOutput()
		switch {
		case err != nil && len(out) == 0:
			t.Skipf("no network namespace here: %v", err)
		case err != nil:
			t.Fatalf("%v\n%s", err, out)
		case bytes.Contains(out, []byte("--- SKIP")):
			t.Skipf("%s", out)
		case !bytes.Contains(out, []byte("--- PASS: TestOnlyTheInterfaceCounts")):
			t.Fatalf("it did not run:\n%s", out)
		}
		return
	}

	if out, err := exec.Command("ip", "link", "add", ap, "type", "veth", "peer", "name", "phone0").CombinedOutput(); err != nil {
		t.Skipf("no interfaces can be made here: %v: %s", err, out)
	}
	phone, phoneTid := newPlace(t)
	computer, computerTid := newPlace(t)
	ip(t, fmt.Sprintf(`
		link add %s type veth peer name home0
		link set phone0 netns %d
		link set home0 netns %d
		link set lo up
		addr add %s/24 dev %s
		link set %s up
		addr add 192.0.2.20/24 dev %s
		link set %s up
		route add 192.168.77.66 dev %s`, station, phoneTid, computerTid, apAddress, ap, ap, station, station, station))
	phone.do(func() { ip(t, "addr add 192.168.77.5/24 dev phone0\nlink set phone0 up") })
	computer.do(func() {
		ip(t, `addr add 192.0.2.30/24 dev home0
			addr add 192.168.77.66/32 dev home0
			link set home0 up
			route add 192.168.77.1 via 192.0.2.20`)
	})
	if t.Failed() {
		return
	}

	g := device(t)
	v := visitor(t, g)
	put(t, filepath.Join(g.p.Net, ap, "address"), []byte("02:00:00:00:be:f0\n"))
	c := v.s.Conn
	c.JoinFor, c.APFor, c.APStart, c.Poll = 50*time.Millisecond, time.Hour, time.Second, 2*time.Millisecond
	c.Serve = func(ctx context.Context) error { <-ctx.Done(); return nil }
	c.Announce = func(ctx context.Context, _, _ string, _ func([]string)) error { <-ctx.Done(); return nil }
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- v.s.Serve(ctx, ":80") }()
	defer func() {
		cancel()
		if err := <-served; err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, "the device's own network", netIs(c, NetAP))

	onPhone := phone.client(t, v, apAddress, "")
	onPhone.signIn()
	token, session := onPhone.token(), onPhone.cookie()
	before := print(t, g)
	for name, at := range map[string]*visit{
		"at its own address":                    computer.client(t, v, "192.0.2.20", ""),
		"at the own network's address":          computer.client(t, v, apAddress, ""),
		"at and from the own network's address": computer.client(t, v, apAddress, "192.168.77.66"),
	} {
		if b := at.get("/"); !gated(b) {
			t.Errorf("a computer on another network, %s, is let in without the button", name)
		}
		if _, b := at.do(http.MethodGet, "/", "", nil, with(session)); !gated(b) {
			t.Errorf("%s: the phone's session opens the page", name)
		}
		form := url.Values{"token": {token}, "slot": {"b"}}
		if code, _ := at.do(http.MethodPost, "/slot", formType, strings.NewReader(form.Encode()), with(session)); code != http.StatusUnauthorized {
			t.Errorf("%s: a change with the phone's session: %d", name, code)
		}
	}
	v.idle()
	if print(t, g) != before {
		t.Error("something changed")
	}

	// The device moves to a network it knows: the phone's way is no different from any other then.
	home := Network{"Example Home", sampleKey(1)}
	v.air.add(home)
	if code, _ := onPhone.post("/wifi", onPhone.wifiForm(home.SSID, home.Password)); code != http.StatusOK {
		t.Errorf("joining: %d", code)
	}
	waitFor(t, "the known network", netIs(c, NetHome))
	if b := onPhone.get("/"); !gated(b) {
		t.Error("the session outlives the device's own network")
	}
}

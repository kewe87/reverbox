//go:build linux

package rescue

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/nacl/box"
)

// visit is a browser at a rescue page.
type visit struct {
	t   *testing.T
	s   *Server
	url string
	c   *http.Client
	out *bytes.Buffer
	air *air

	leave func() // closes the device's own network, for a browser on it (overOwn)
}

func visitor(t *testing.T, g *Guard) *visit {
	t.Helper()
	put(t, filepath.Join(g.p.Net, station, "address"), []byte("02:00:00:00:be:ef\n"))
	a := &air{t: t, networks: map[string]string{}, running: map[string]*fakeProc{}}
	out := &bytes.Buffer{}
	log := NewLog(out)
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	c := NewConnection(a, g, log)
	s := NewServer(g, c, a, log, ReasonTries)
	s.Linger = 0
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &visit{t: t, s: s, url: srv.URL, c: &http.Client{Jar: jar}, out: out, air: a}
}

// do sends a request as a browser on the page would, unless change says otherwise, and gives the answer.
func (v *visit) do(method, path, kind string, body io.Reader, change func(*http.Request)) (int, string) {
	v.t.Helper()
	r, err := http.NewRequestWithContext(v.t.Context(), method, v.url+path, body)
	if err != nil {
		v.t.Fatal(err)
	}
	if method == http.MethodPost {
		r.Header.Set("Origin", v.url)
		r.Header.Set("Content-Type", kind)
	}
	if change != nil {
		change(r)
	}
	resp, err := v.c.Do(r)
	if err != nil {
		v.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		v.t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func (v *visit) get(path string) string {
	_, b := v.do(http.MethodGet, path, "", nil, nil)
	return b
}

const formType = "application/x-www-form-urlencoded"

func (v *visit) post(path string, form url.Values) (int, string) {
	v.t.Helper()
	return v.do(http.MethodPost, path, formType, strings.NewReader(form.Encode()), nil)
}

var tokenRE = regexp.MustCompile(`name="token" value="([^"]+)"`)

func (v *visit) token() string {
	v.t.Helper()
	m := tokenRE.FindStringSubmatch(v.get("/"))
	if m == nil {
		v.t.Fatal("the page has no token")
	}
	return m[1]
}

// signIn has the button approve this browser: it waits on the page, and then the button is pressed.
func (v *visit) signIn() {
	v.t.Helper()
	v.get("/")
	v.get("/")
	if !v.s.Press(0) {
		v.t.Fatal("the button approved nobody")
	}
	if !approved(v.get("/")) {
		v.t.Fatal("the page is not open after the button")
	}
}

// approved is whether a page is the one behind the button.
func approved(page string) bool { return strings.Contains(page, `<script src="/seal.js">`) }

// cookie is the session a browser has.
func (v *visit) cookie() string {
	v.t.Helper()
	at, err := url.Parse(v.url)
	if err != nil {
		v.t.Fatal(err)
	}
	for _, c := range v.c.Jar.Cookies(at) {
		if c.Name == cookieName {
			return c.Value
		}
	}
	v.t.Fatal("the browser has no session")
	return ""
}

// grant approves a browser as the button does, without ending another's approval.
func (v *visit) grant() {
	v.t.Helper()
	v.get("/")
	id := v.cookie()
	v.s.smu.Lock()
	defer v.s.smu.Unlock()
	v.s.sessions[id].until = v.s.now().Add(approvedFor)
}

var sealRE = regexp.MustCompile(`data-key="([^"]+)"`)

// seal is what the page's script sends for a password, for the key the page shows.
func seal(t *testing.T, key, password string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		t.Fatalf("the page's key %q: %v", key, err)
	}
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var theirs [32]byte
	copy(theirs[:], raw)
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(box.Seal(append(pub[:], nonce[:]...), []byte(password), &nonce, &theirs, priv))
}

// wifiForm is what the page's form sends for another network, with the script's help: the name and the
// password sealed together.
func (v *visit) wifiForm(name, password string) url.Values {
	v.t.Helper()
	page := v.get("/")
	token := tokenRE.FindStringSubmatch(page)
	key := sealRE.FindStringSubmatch(page)
	if token == nil || key == nil {
		v.t.Fatal("the page has no form for a network")
	}
	return url.Values{"token": {token[1]}, "other": {name}, "sealed": {seal(v.t, key[1], name+"\x00"+password)}}
}

// send uploads a release's three files.
func (v *visit) send(token string, manifest, sig, file []byte) (int, string) {
	v.t.Helper()
	return v.sendAs(nil, token, manifest, sig, file)
}

func (v *visit) sendAs(change func(*http.Request), token string, manifest, sig, file []byte) (int, string) {
	v.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("token", token)
	for _, f := range []struct {
		name string
		b    []byte
	}{{"manifest.json", manifest}, {"manifest.json.sig", sig}, {"file", file}} {
		p, err := w.CreateFormFile("files", f.name)
		if err != nil {
			v.t.Fatal(err)
		}
		_, _ = p.Write(f.b)
	}
	_ = w.Close()
	return v.do(http.MethodPost, "/upload", w.FormDataContentType(), &b, change)
}

func (v *visit) idle() {
	v.t.Helper()
	waitFor(v.t, "the job to end", func() bool { return v.s.running() == "" })
}

// print is everything on the device a page could change.
func print(t *testing.T, g *Guard) string {
	t.Helper()
	var b strings.Builder
	root := filepath.Dir(filepath.Dir(g.p.Store))
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || strings.HasPrefix(path, g.p.Run) {
			return err
		}
		if d.Type().IsRegular() {
			x, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			b.WriteString(path + " " + sum(x) + "\n")
		} else {
			b.WriteString(path + "\n")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

var changes = []string{"/logout", "/wifi", "/fetch", "/renew", "/link", "/offer", "/install", "/discard", "/restore-boot", "/slot", "/restart", "/upload", "/key", "/key-remove", "/key-cancel"}

// Every route that changes something is in changes: a new one has to be, or this fails.
func TestEveryChangeIsListed(t *testing.T) {
	tree, err := parser.ParseFile(token.NewFileSet(), "server.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	ast.Inspect(tree, func(n ast.Node) bool {
		if f, ok := n.(*ast.FuncDecl); ok && f.Name.Name != "Handler" {
			return false
		}
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			s, _ := strconv.Unquote(l.Value)
			s = strings.TrimPrefix(s, "POST ")
			if len(s) > 1 && s[0] == '/' {
				have[s] = true
			}
		}
		return true
	})
	for _, c := range changes {
		delete(have, c)
	}
	if len(have) > 0 {
		t.Errorf("routes without a test of their guards: %v", have)
	}
}

func TestNoChangeWithoutTheButton(t *testing.T) {
	g := setup{prev: true, trial: "sum"}.device(t)
	m, sig := testSigner(t).release(t, "v1.0.20", nil, newImage)
	v := visitor(t, g)
	before := print(t, g)
	form := url.Values{"token": {"x"}, "slot": {"b"}, "kind": {KindBoot}, "ssid": {"x"}}
	for _, path := range changes {
		var code int
		switch path {
		case "/upload":
			code, _ = v.send("x", m, sig, newImage)
		case "/key":
			code, _ = v.sendKey("x", []byte(releaseKey))
		default:
			code, _ = v.post(path, form)
		}
		if code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", path, code)
		}
	}
	for _, path := range []string{"/log", "/nacl.js", "/seal.js"} {
		if code, _ := v.do(http.MethodGet, path, "", nil, nil); code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", path, code)
		}
	}

	// Approved, but with the wrong token.
	v.signIn()
	for _, path := range changes {
		var code int
		switch path {
		case "/upload":
			code, _ = v.send("x", m, sig, newImage)
		case "/key":
			code, _ = v.sendKey("x", []byte(releaseKey))
		default:
			code, _ = v.post(path, form)
		}
		if code != http.StatusForbidden {
			t.Errorf("%s with a wrong token: %d", path, code)
		}
	}
	v.idle()
	if print(t, g) != before {
		t.Error("something changed")
	}
	if v.air.restarts != 0 {
		t.Error("it restarted")
	}
	// And by a link rather than a form.
	form.Set("token", v.token())
	for _, path := range changes {
		_, _ = v.do(http.MethodGet, path+"?"+form.Encode(), "", nil, nil)
	}
	v.idle()
	if print(t, g) != before || v.air.restarts != 0 {
		t.Error("a link changed something")
	}
}

func TestForeignPages(t *testing.T) {
	g := device(t)
	v := visitor(t, g)
	v.signIn()
	form := url.Values{"token": {v.token()}, "slot": {"b"}}
	before := print(t, g)
	for name, change := range map[string]func(*http.Request){
		"another origin": func(r *http.Request) { r.Header.Set("Origin", "http://example.com") },
		"an origin that starts alike": func(r *http.Request) {
			r.Header.Set("Origin", v.url+".example.com")
		},
		"no known origin": func(r *http.Request) { r.Header.Set("Origin", "null") },
		"https":           func(r *http.Request) { r.Header.Set("Origin", strings.Replace(v.url, "http:", "https:", 1)) },
		"neither origin nor referer": func(r *http.Request) {
			r.Header.Del("Origin")
		},
		"another referer": func(r *http.Request) {
			r.Header.Del("Origin")
			r.Header.Set("Referer", "http://example.com/"+v.url)
		},
		"another host": func(r *http.Request) { r.Host = "example.com"; r.Header.Set("Origin", "http://example.com") },
	} {
		if code, _ := v.do(http.MethodPost, "/slot", formType, strings.NewReader(form.Encode()), change); code != http.StatusForbidden {
			t.Errorf("%s: %d", name, code)
		}
	}
	v.idle()
	if print(t, g) != before {
		t.Error("something changed")
	}
	// A browser that sends only a referer is let through.
	code, _ := v.do(http.MethodPost, "/slot", formType, strings.NewReader(form.Encode()), func(r *http.Request) {
		r.Header.Del("Origin")
		r.Header.Set("Referer", v.url+"/")
	})
	v.idle()
	if slots, _ := Slots(g.p); code != 200 || !slots[1].Active {
		t.Errorf("with a referer: %d", code)
	}
	// Any other name for the device leads to its address and shows nothing.
	v.c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, v.url+"/generate_204", nil)
	r.Host = "connectivity.example.com"
	resp, err := v.c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != v.url+"/" {
		t.Errorf("another name: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestUploadAndInstall(t *testing.T) {
	g := device(t)
	v := visitor(t, g)
	m, sig := testSigner(t).release(t, "v1.0.20", system(t), newImage)
	v.signIn()
	token := v.token()

	bad := bytes.Clone(newImage)
	bad[5000] ^= 1
	if _, b := v.send(token, m, sig, bad); !strings.Contains(b, say(en, "err_file")) {
		t.Error("a changed file was not refused")
	}
	if _, b := v.send(token, m, append([]byte("AAAA"), sig...), newImage); !strings.Contains(b, say(en, "err_manifest")) {
		t.Error("a wrong signature was not refused")
	}
	_, b := v.send(token, m, sig, newImage)
	if !strings.Contains(b, say(en, "ready")) || !strings.Contains(b, "v1.0.20") || inRecovery(t, g.p) != sum(oldImage) {
		t.Fatal("the good one does not wait to be installed")
	}
	if code, _ := v.post("/install", url.Values{"token": {token}, "sum": {sum(oldImage)}}); code != http.StatusConflict {
		t.Errorf("another one than shown: %d", code)
	}
	v.post("/install", url.Values{"token": {token}, "sum": {sum(newImage)}})
	v.idle()
	if inRecovery(t, g.p) != sum(newImage) || !strings.Contains(v.get("/"), say(en, "done_boot")) {
		t.Error("the image was not installed")
	}
	v.post("/restore-boot", url.Values{"token": {token}})
	v.idle()
	if inRecovery(t, g.p) != sum(oldImage) {
		t.Error("the previous image was not put back")
	}

	v.send(token, m, sig, system(t))
	v.post("/install", url.Values{"token": {token}, "sum": {sum(system(t))}})
	v.idle()
	if slots, _ := Slots(g.p); slots[1].State != "trial 2" || !slots[1].Active {
		t.Errorf("slots %+v", slots)
	}

	v.send(token, m, sig, newImage)
	v.post("/discard", url.Values{"token": {token}})
	if exists(filepath.Join(g.p.Store, stageName)) || strings.Contains(v.get("/"), say(en, "ready_go")+"</button>") {
		t.Error("a discarded file is still there")
	}

	setMisc(t, g.p, 4, "")
	if _, b := v.post("/restart", url.Values{"token": {token}}); !strings.Contains(b, "restarting") {
		t.Error("the restart is not announced")
	}
	waitFor(t, "the restart", func() bool { v.air.mu.Lock(); defer v.air.mu.Unlock(); return v.air.restarts == 1 })
	if m := readMisc(t, g.p); m != (Misc{Message: messageBoot}) {
		t.Errorf("misc = %+v", m)
	}
}

func TestOneThingAtATime(t *testing.T) {
	g := device(t)
	v := visitor(t, g)
	v.signIn()
	token := v.token()
	wifi := v.wifiForm("x", sampleKey(1)) // taken while the page still has its form
	if !v.s.begin("install") {
		t.Fatal("busy at the start")
	}
	before := print(t, g)
	for _, path := range []string{"/wifi", "/fetch", "/renew", "/restore-boot", "/slot", "/restart", "/discard"} {
		form := url.Values{"token": {token}, "slot": {"b"}, "kind": {KindBoot}, "ssid": {"x"}}
		if path == "/wifi" {
			form = wifi
		}
		if code, _ := v.post(path, form); code != http.StatusConflict {
			t.Errorf("%s while installing: %d", path, code)
		}
	}
	if print(t, g) != before {
		t.Error("something changed")
	}
	v.s.end("done_slot", nil)
}

func TestRestartRefusedWithoutAnImage(t *testing.T) {
	g := device(t)
	v := visitor(t, g)
	v.signIn()
	token := v.token()
	partition(t, g.p.Recovery, partSize, nil)
	_, b := v.post("/restart", url.Values{"token": {token}})
	if v.air.restarts != 0 || !strings.Contains(b, say(en, "restart_no_image")) || readMisc(t, g.p).Message != "" {
		t.Error("it restarts into nothing")
	}
}

func TestNoSecretsOnThePage(t *testing.T) {
	g := device(t)
	home := Network{"Example Home", sampleKey(1)}
	put(t, filepath.Join(g.p.Data, dataWifi), []byte(configFor("/run/wpa", savedOf(home))))
	v := visitor(t, g)
	v.s.Conn.known()
	outside := v.get("/")
	v.signIn()
	form := v.wifiForm("New", sampleKey(2))
	// Nothing of what is sent holds the password as it is.
	for _, said := range []string{form.Encode(), form.Get("sealed")} {
		if raw, err := base64.StdEncoding.DecodeString(said); strings.Contains(said, sampleKey(2)) || err == nil && bytes.Contains(raw, []byte(sampleKey(2))) {
			t.Error("the password crosses as it is")
		}
	}
	if code, _ := v.post("/wifi", form); code != http.StatusOK {
		t.Errorf("joining: %d", code)
	}
	if n := <-v.s.Conn.want; n != (Network{"New", sampleKey(2)}) {
		t.Errorf("asked to join %q", n.SSID)
	}
	slog.Error("a careless line", "key", sampleKey(2), "psk", pskOf(home.SSID, home.Password))
	inside, log := v.get("/"), v.get("/log")
	v.s.Log.mu.Lock()
	defer v.s.Log.mu.Unlock()
	for where, text := range map[string]string{"the page outside": outside, "the page": inside, "the log": log, "the output": v.out.String()} {
		for _, secret := range []string{home.Password, pskOf(home.SSID, home.Password), sampleKey(2), pskOf("New", sampleKey(2))} {
			if strings.Contains(text, secret) {
				t.Errorf("%s has %q", where, secret)
			}
		}
	}
	if strings.Contains(log, home.SSID) || !strings.Contains(log, "a careless line") {
		t.Errorf("the log %q", log)
	}
	for _, s := range []string{home.SSID, "v1.0.10", short(sum(oldImage))} {
		if strings.Contains(outside, s) {
			t.Errorf("the page tells %q to anybody", s)
		}
	}
}

// A password that is sent as it is, or sealed for another key, is not used.
func TestPlainPasswordIsNotTaken(t *testing.T) {
	v := visitor(t, device(t))
	v.signIn()
	plain := v.wifiForm("New", "")
	plain.Set("key", sampleKey(2))
	other := v.wifiForm("New", "")
	key, err := newSealKey()
	if err != nil {
		t.Fatal(err)
	}
	other.Set("sealed", seal(t, base64.StdEncoding.EncodeToString(key.pub[:]), sampleKey(2)))
	junk := v.wifiForm("New", "")
	junk.Set("sealed", base64.StdEncoding.EncodeToString([]byte(sampleKey(2))))
	// What was sealed for one network is not sent on under another's name, nor without a name, nor left out.
	moved := v.wifiForm("New", sampleKey(2))
	moved.Set("other", "Elsewhere")
	nameless := v.wifiForm("New", "")
	nameless.Set("sealed", seal(t, sealRE.FindStringSubmatch(v.get("/"))[1], sampleKey(2)))
	none := v.wifiForm("New", "")
	none.Del("sealed")
	for name, form := range map[string]url.Values{"as it is": plain, "for another key": other, "no box at all": junk,
		"for another network": moved, "without a name": nameless, "no seal": none} {
		if code, b := v.post("/wifi", form); code != http.StatusBadRequest || !strings.Contains(b, esc(say(en, "err_sealed"))) {
			t.Errorf("%s: %d", name, code)
		}
	}
	select {
	case n := <-v.s.Conn.want:
		t.Errorf("asked to join %q", n.SSID)
	default:
	}
	// The field the password is typed into has no name, and is off without the script: nothing sends it.
	page := v.get("/")
	if !strings.Contains(page, `<input type="password" data-secret maxlength="64" autocomplete="off" disabled>`) || strings.Contains(page, `name="key" maxlength`) {
		t.Error("the form can send the password as it is")
	}
}

// A password field left empty is taken only for a network the search saw as open.
func TestNoPasswordOnlyForAnOpenNetwork(t *testing.T) {
	v := visitor(t, device(t))
	v.signIn()
	v.s.Conn.update(func(n *NetStatus) {
		n.Found = []Found{{SSID: "Example Home"}, {SSID: "Example Cafe", Open: true}}
	})
	for _, name := range []string{"Example Home", "Not In The List"} {
		if code, b := v.post("/wifi", v.wifiForm(name, "")); code != http.StatusBadRequest || !strings.Contains(b, esc(say(en, "err_open"))) {
			t.Errorf("%s: %d", name, code)
		}
	}
	select {
	case n := <-v.s.Conn.want:
		t.Errorf("asked to join %q", n.SSID)
	default:
	}
	if code, _ := v.post("/wifi", v.wifiForm("Example Cafe", "")); code != http.StatusOK || len(v.s.Conn.want) != 1 {
		t.Errorf("the open network was not taken: %d", code)
	}
}

func TestLanguage(t *testing.T) {
	for accept, want := range map[string]int{
		"": en, "de": de, "de-AT,de;q=0.9,en;q=0.8": de, "en-US,en;q=0.9,de;q=0.8": en, "fr,de;q=0.5": de, "fr": en, "deutsch": en,
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Language", accept)
		if got := langOf(r); got != want {
			t.Errorf("%q: %d", accept, got)
		}
	}
	v := visitor(t, device(t))
	if b := v.get("/?lang=de"); !strings.Contains(b, `<html lang="de">`) || !strings.Contains(b, say(de, "approve")) {
		t.Error("the page does not change to German")
	}
}

// The language chosen on the device holds on the page too, until one is picked there.
func TestPageFollowsScreenLanguage(t *testing.T) {
	v := visitor(t, show(t, "cronos"))
	english := func(r *http.Request) { r.Header.Set("Accept-Language", "en-US,en") }
	page := func(path string) string {
		_, b := v.do(http.MethodGet, path, "", nil, english)
		return b
	}
	if b := page("/"); !strings.Contains(b, `<html lang="en">`) {
		t.Error("with nothing chosen on the device the browser decides")
	}
	v.s.SetScreenLanguage(de)
	if b := page("/"); !strings.Contains(b, `<html lang="de">`) || !strings.Contains(b, screenWords["approve_text"][de]) {
		t.Error("a German screen and an English browser: the pairing text is not German")
	}
	if b := page("/?lang=en"); !strings.Contains(b, `<html lang="en">`) {
		t.Error("what is picked on the page goes first")
	}
	v.s.SetScreenLanguage(en)
	if b := page("/?lang=de"); !strings.Contains(b, `<html lang="de">`) {
		t.Error("what is picked on the page goes first over an English screen")
	}
}

// Every key the code uses has its words in both languages, and every word is used. What the code puts
// together at run time is put together here as well.
func TestWords(t *testing.T) {
	used := map[string]bool{}
	for _, k := range []string{"slot_good", "slot_trial", "slot_bad", "slot_none", "kind_system", "kind_boot", "ready_system", "ready_boot", "offer_system", "offer_boot", "flash_system", "flash_boot"} {
		used[k] = true
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "words.go" {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING {
					used[s] = true
				}
			case *ast.CallExpr:
				if f, ok := n.Fun.(*ast.Ident); ok && f.Name == "refused" {
					if l, ok := n.Args[0].(*ast.BasicLit); ok {
						if s, _ := strconv.Unquote(l.Value); words[s] == [2]string{} {
							t.Errorf("%s: no words for %q", file, s)
						}
					}
				}
				f, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || len(n.Args) == 0 {
					return true
				}
				key := ""
				for i, a := range n.Args {
					if l, ok := a.(*ast.BasicLit); ok && l.Kind == token.STRING {
						s, _ := strconv.Unquote(l.Value)
						switch {
						case f.Sel.Name == "t" && i == 0, f.Sel.Name == "field" && i == 0, f.Sel.Name == "row" && i == 0, f.Sel.Name == "form" && i == 2, f.Sel.Name == "refuse" && i == 3:
							key = s
						case f.Sel.Name == "begin" && i == 0, f.Sel.Name == "run" && i == 0:
							// A job has a sentence while it runs and one for when it fails.
							used["job_"+s], used["err_"+s] = true, true
						}
					}
				}
				if _, there := words[key]; key != "" && !there {
					t.Errorf("%s: no words for %q", file, key)
				}
			}
			return true
		})
	}
	for k, w := range words {
		if w[en] == "" || w[de] == "" {
			t.Errorf("%q is missing a language", k)
		}
		if !used[k] {
			t.Errorf("%q is not used", k)
		}
	}
	for _, r := range []Reason{ReasonAsked, ReasonNoWiFi, ReasonTries, ReasonNoSystem, ReasonNoImage, ReasonUnread, ReasonNoPrev, ReasonMisc, ReasonWrite} {
		if _, ok := words[string(r)]; !ok {
			t.Errorf("no words for %q", r)
		}
	}
	for _, j := range []string{"upload", "fetch", "install", "restore", "slot"} {
		for _, k := range []string{"job_" + j, "err_" + j} {
			if _, ok := words[k]; !ok {
				t.Errorf("no words for %q", k)
			}
		}
	}
}

// The page names no product: this system starts whatever firmware the device has. That holds for its words, and
// for what comes from elsewhere, a system's release line or an error with a path in it.
func TestPageNamesNoProduct(t *testing.T) {
	const product = "techo5"
	for k, w := range words {
		for _, text := range w {
			if strings.Contains(strings.ToLower(text), product) {
				t.Errorf("%s: %q", k, text)
			}
		}
	}

	g := device(t)
	put(t, filepath.Join(g.p.Store, "slots/a/etc/techo5-release"), []byte("techo5 v1.0.114.1_test-2 radar\n"))
	put(t, filepath.Join(g.p.Store, "slots/b/etc/techo5-release"), []byte("TECHO5 homemade\n"))
	v := visitor(t, g)
	look := func(name string, want ...string) {
		t.Helper()
		for _, lang := range []string{"en", "de"} {
			_, b := v.do(http.MethodGet, "/", "", nil, func(r *http.Request) { r.Header.Set("Accept-Language", lang) })
			if at := strings.Index(strings.ToLower(b), product); at >= 0 {
				t.Errorf("%s, %s: ...%s", name, lang, b[max(0, at-60):min(len(b), at+60)])
			}
			for _, w := range want {
				if !strings.Contains(b, w) {
					t.Errorf("%s, %s: no %q", name, lang, w)
				}
			}
		}
	}
	look("signed out")
	v.signIn()
	look("signed in", `<span class="note">v1.0.114.1_test-2</span>`, `<span class="note">homemade</span>`)

	v.s.begin("install")
	look("at work")
	v.s.end("", fmt.Errorf("open /store/techo5/slots/a: %w", os.ErrPermission))
	look("a failure", `<p class="note">open permission denied</p>`)
	if !strings.Contains(v.get("/log"), "/store/techo5/slots/a") {
		t.Error("the log lacks the path of the failure")
	}

	key := testSigner(t)
	m, sig := key.release(t, "v1.0.20", nil, newImage)
	v.send(v.token(), m, sig, newImage)
	look("waiting to be installed", "v1.0.20")

	partition(t, g.p.Recovery, partSize, nil)
	v.s.begin("restart")
	v.s.end("", g.Again())
	look("no normal start", "a normal start is not possible")
}

// Text from outside, a network's name or a system's release line, does not become part of the page.
func TestPageEscapes(t *testing.T) {
	g := device(t)
	evil := `"><script>alert(1)</script>`
	put(t, filepath.Join(g.p.Store, "slots/a/etc/techo5-release"), []byte(evil))
	v := visitor(t, g)
	v.s.Conn.update(func(s *NetStatus) { s.Found, s.Failed, s.SSID = []Found{{SSID: evil}}, evil, evil })
	v.signIn()
	if b := v.get("/"); strings.Contains(b, "<script>") || strings.Count(b, "<script") != 2 || strings.Count(b, "&lt;script&gt;") < 4 {
		t.Error("the page takes in markup")
	}
}

func TestSweep(t *testing.T) {
	g := device(t)
	for _, dir := range []string{g.p.Store, g.p.Run} {
		left := []string{"rescue-upload", "rescue-prev", "rescue-system", "rescue-boot", "rescue-system.0123456789abcdef.part", "rescue-boot.0123456789abcdef.part"}
		for _, name := range left {
			put(t, filepath.Join(dir, incoming, name), []byte("half"))
		}
		others := []string{"daemon", "daemon.part", "rescue-wifi.conf"}
		for _, name := range others {
			put(t, filepath.Join(dir, incoming, name), []byte("its own"))
		}
		g.Sweep()
		for _, name := range left {
			if exists(filepath.Join(dir, incoming, name)) {
				t.Errorf("%s is still in %s", name, dir)
			}
		}
		for _, name := range others {
			if !exists(filepath.Join(dir, incoming, name)) {
				t.Errorf("%s is gone from %s", name, dir)
			}
		}
	}
}

// TestServe runs the whole program's part against files, as serve --root does.
func TestServe(t *testing.T) {
	g := device(t)
	log := NewLog(io.Discard)
	s := NewServer(g, NewConnection(Nowhere{}, g, log), Nowhere{}, log, Why(g.p))
	if s.Reason != ReasonWrite {
		t.Errorf("reason %q for a device decide would have sent back", s.Reason)
	}
	if err := s.Serve(t.Context(), "256.0.0.1:0"); err == nil {
		t.Error("it serves on an address that is none")
	}
	if got := fmt.Sprint(Verdict(ExitStay, ReasonTries, nil)); !strings.Contains(got, "why_tries") {
		t.Errorf("verdict %q", got)
	}
}

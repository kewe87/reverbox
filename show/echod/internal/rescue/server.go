//go:build linux

package rescue

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Server is the rescue page: the web's way to the Actions. What it shows before the button on the device
// approved the browser (gate.go) is the system's name and a request to press it; everything else needs that
// approval, and every change a request that came from the page itself (guarded).
type Server struct {
	*Actions

	// Button is what a person presses to be let in.
	Button Button

	smu      sync.Mutex
	sessions map[string]*session
	own      netID     // the device's own network while the page is on it, or 0
	nets     netID     // how often it was
	noButton bool      // the button cannot be read
	opened   time.Time // when a browser last came to the page, not counting its loading itself again

	screenLang atomic.Int32 // the language chosen on the device, its column plus one; 0 for none
}

const (
	cookieName = "techo5_rescue"
	langCookie = "techo5_lang"

	maxForm = 16 << 10
)

// NewServer is the page for a device in the rescue system because of why.
func NewServer(g *Guard, c *Connection, h Host, l *Log, why Reason) *Server {
	s := &Server{
		Actions: NewActions(g, c, h, l, why), Button: actionButton{g: g, long: longPress},
		sessions: map[string]*session{},
	}
	if g.p.Screen != nil {
		s.Button = volumeKeys{g: g}
	}
	c.Page, c.Used, c.Moved = s.openOwn, s.used, s.endApprovals
	return s
}

// reasonFile keeps why the device is here until the restart. This program may crash and start again after it
// changed what the reason was found in.
const reasonFile = "reason"

func (g *Guard) keepReason(why Reason) {
	if _, err := g.PutRun(reasonFile, []byte(why), 0o600); err != nil {
		slog.Warn("rescue: the reason could not be kept", "err", err)
	}
}

// Why is why this device stays: what decide found, or what was done here since, and without either looked at
// again.
func Why(p Paths) Reason {
	if why := firstLine(filepath.Join(p.Run, reasonFile)); strings.HasPrefix(why, "why_") {
		if _, ok := words[why]; ok {
			return Reason(why)
		}
	}
	if p.Screen != nil {
		return ReasonAsked // the loader says why where it knows (the reason file)
	}
	if why := judge(look(p)); why != ReasonNone && why != ReasonTrialBack {
		return why
	}
	return ReasonWrite // decide would have left, and could not
}

func home(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusSeeOther) }

// refusalStatus is the HTTP status of an action that was not taken on; the others are conflicts.
var refusalStatus = map[string]int{
	"err_wifi": http.StatusBadRequest, "err_open": http.StatusBadRequest, "err_fetch": http.StatusBadRequest, "err_link_bad": http.StatusBadRequest,
	"err_key_builtin": http.StatusBadRequest, "err_key_button": http.StatusServiceUnavailable,
	"err_key_not_yours": http.StatusForbidden,
}

// answer sends the browser back to the page after an action, with why it was not taken on when it was not.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, err error) {
	var no *Refused
	if !errors.As(err, &no) {
		home(w, r) // how it went is said on the page
		return
	}
	n := note{key: no.Why, bad: true}
	if no.Wait > 0 {
		n.after = spell(no.Wait) + "."
	}
	status, ok := refusalStatus[no.Why]
	if !ok {
		status = http.StatusConflict
	}
	s.say(w, r, status, n)
}

// Handler is the page's routes behind their checks.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /log", s.signedIn(s.downloadLog))
	mux.HandleFunc("GET /nacl.js", s.signedIn(script(naclJS)))
	mux.HandleFunc("GET /seal.js", s.signedIn(script(sealJS)))
	for path, f := range map[string]http.HandlerFunc{
		"/logout": s.logout, "/wifi": s.wifi, "/fetch": s.fetch, "/renew": s.renew, "/link": s.link, "/offer": s.take, "/install": s.install, "/discard": s.discard,
		"/restore-boot": s.restoreBoot, "/slot": s.slot, "/restart": s.restart, "/key-remove": s.removeKey, "/key-cancel": s.cancelKey,
	} {
		mux.HandleFunc("POST "+path, s.signedIn(s.form(f)))
	}
	mux.HandleFunc("POST /upload", s.signedIn(s.upload))
	mux.HandleFunc("POST /key", s.signedIn(s.uploadKey))
	// A phone that looks for the internet is led to the page, by whatever name it asked for.
	mux.HandleFunc("GET /", home)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Not no-referrer: with that a browser sends "Origin: null" with the page's own forms.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		self := ownAddress(r)
		if self == "" || !strings.EqualFold(r.Host, self) {
			// Another name for this device: a phone on its network, where every name leads here, or a site
			// that had its own name point here. Only the address gets the page.
			if self == "" || r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "wrong host", http.StatusForbidden)
				return
			}
			http.Redirect(w, r, "http://"+self+"/", http.StatusFound)
			return
		}
		if r.Method == http.MethodPost && !fromHere(r, self) {
			http.Error(w, "wrong origin", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// ownAddress is the address this request came in on, as a browser writes it.
func ownAddress(r *http.Request) string {
	a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return ""
	}
	if host, port, err := net.SplitHostPort(a.String()); err == nil && port == "80" {
		return host
	}
	return a.String()
}

// fromHere is whether a request was sent by a page of this server's: by its Origin, or by the Referer from a
// browser that sends none.
func fromHere(r *http.Request, self string) bool {
	from := r.Header.Get("Origin")
	if from == "" {
		from = r.Header.Get("Referer")
	}
	u, err := url.Parse(from)
	return err == nil && u.Scheme == "http" && strings.EqualFold(u.Host, self)
}

// --- The approval.

type sessionKey struct{}

func (s *Server) signedIn(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		have := s.sessionOf(r)
		if have == nil {
			w.Header().Set("Connection", "close") // whatever it is sending
			s.refuse(w, r, http.StatusUnauthorized, "approve_first")
			return
		}
		f(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, have)))
	}
}

// form reads a small form and checks its token.
func (s *Server) form(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !readForm(w, r) || !tokenRight(r, r.PostFormValue("token")) {
			s.refuse(w, r, http.StatusForbidden, "err_token")
			return
		}
		f(w, r)
	}
}

func readForm(w http.ResponseWriter, r *http.Request) bool {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Second))
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	return r.ParseForm() == nil
}

func tokenRight(r *http.Request, token string) bool {
	have, ok := r.Context().Value(sessionKey{}).(*session)
	return ok && same(token, have.token)
}

// same compares without telling by its time how much was right, or how long the right one is.
func same(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

// --- What the page can do: its forms, handed to the Actions.

func (s *Server) wifi(w http.ResponseWriter, r *http.Request) {
	n := Network{SSID: r.PostFormValue("ssid")}
	named := n.SSID // as it was sent, which is what the script sealed
	if typed := r.PostFormValue("other"); strings.TrimSpace(typed) != "" {
		// A phone's keyboard puts a space behind a word, and some networks do have one there.
		n.SSID, named = strings.TrimSpace(typed), typed
		for _, f := range s.Networks() {
			if f.SSID == typed {
				n.SSID = typed
			}
		}
	}
	// The password comes sealed (seal.go). One that was sent as it is is not taken, whatever it is.
	if r.PostFormValue("key") != "" {
		s.refuse(w, r, http.StatusBadRequest, "err_sealed")
		return
	}
	// The name comes sealed with it, also without a password, and has to be the one the form names.
	have, _ := r.Context().Value(sessionKey{}).(*session)
	plain, err := s.sealOf(have).open(r.PostFormValue("sealed"))
	sealedName, password, ok := strings.Cut(plain, "\x00")
	if err != nil || !ok || sealedName != named {
		s.refuse(w, r, http.StatusBadRequest, "err_sealed")
		return
	}
	n.Password = password
	if err := s.Join(n); err != nil {
		s.answer(w, r, err)
		return
	}
	s.say(w, r, http.StatusOK, note{key: "joining", after: "http://" + s.Conn.hostName() + ".local", list: []string{"joining_router", "joining_back"}})
}

// upload takes a release's manifest, its signature and one file it names (Actions.Upload).
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "multipart/form-data" {
		s.refuse(w, r, http.StatusBadRequest, "err_upload")
		return
	}
	const small = 64 << 10
	r.Body = &patientReader{ReadCloser: http.MaxBytesReader(w, r.Body, maxSystem+4*small), c: http.NewResponseController(w)}
	parts, err := r.MultipartReader()
	if err != nil {
		s.refuse(w, r, http.StatusBadRequest, "err_upload")
		return
	}
	// The token first, before anything is taken in.
	p, err := parts.NextPart()
	if err != nil {
		s.refuse(w, r, http.StatusBadRequest, "err_upload")
		return
	}
	token, err := io.ReadAll(io.LimitReader(p, 1<<10))
	if err != nil || p.FormName() != "token" || !tokenRight(r, string(token)) {
		s.letFinish(w, r)
		s.refuse(w, r, http.StatusForbidden, "err_token")
		return
	}
	if err := s.Upload(parts); err != nil {
		s.letFinish(w, r)
		s.answer(w, r, err)
		return
	}
	home(w, r)
}

// finishFor is how long the rest of a refused upload is read at the most.
const finishFor = 2 * time.Minute

// letFinish reads what is left of a refused upload and throws it away. A browser shows no answer before it has
// sent everything: with the connection closed on it, the person sees that instead of the reason.
func (s *Server) letFinish(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Connection", "close")
	buf := make([]byte, 64<<10)
	for end := time.Now().Add(finishFor); time.Now().Before(end); {
		if _, err := r.Body.Read(buf); err != nil {
			return
		}
	}
}

// patientReader gives a slow upload time as long as something arrives, and ends one that has stopped.
type patientReader struct {
	io.ReadCloser
	c *http.ResponseController
}

func (p *patientReader) Read(b []byte) (int, error) {
	_ = p.c.SetReadDeadline(time.Now().Add(time.Minute))
	return p.ReadCloser.Read(b)
}

func (s *Server) fetch(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, s.Fetch(r.PostFormValue("kind")))
}

func (s *Server) renew(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, s.Renew(r.PostFormValue("kind")))
}

func (s *Server) link(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, s.Link(r.PostFormValue("url")))
}

func (s *Server) take(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, s.TakeOffer(r.PostFormValue("sum"), r.PostFormValue("kind")))
}

func (s *Server) install(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, s.Install(r.PostFormValue("sum")))
}

func (s *Server) discard(w http.ResponseWriter, r *http.Request) { s.answer(w, r, s.Discard()) }

func (s *Server) restoreBoot(w http.ResponseWriter, r *http.Request) { s.answer(w, r, s.RestoreBoot()) }

func (s *Server) slot(w http.ResponseWriter, r *http.Request) {
	s.answer(w, r, s.SwitchSlot(r.PostFormValue("slot")))
}

func (s *Server) restart(w http.ResponseWriter, r *http.Request) {
	if err := s.Restart(); err != nil {
		s.answer(w, r, err)
		return
	}
	s.say(w, r, http.StatusOK, note{key: "restarting"})
}

func (s *Server) downloadLog(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rescue.log"`)
	_, _ = io.WriteString(w, s.Report())
}

// crumbs are the lines TECHO5's init and this system's leave in misc of how far each start came.
func crumbs(dev string) string {
	f, err := os.Open(dev)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, blockSize)
	var out strings.Builder
	for n := int64(triesBlock); n < 512; n++ {
		if _, err := f.ReadAt(b, n*blockSize); err != nil {
			break
		}
		if line, _, _ := strings.Cut(strings.TrimRight(string(b), "\x00"), "\n"); strings.HasPrefix(line, "TECHO5-") {
			out.WriteString(strconv.FormatInt(n, 10) + " " + line + "\n")
		}
	}
	return out.String()
}

// Serve runs the network, the button and the page until ctx ends. addr is where the page listens, ":80" on the
// device.
func (s *Server) Serve(ctx context.Context, addr string) error {
	l, err := listenPage(ctx, addr, "")
	if err != nil {
		return err
	}
	slog.Info("rescue: the page is up", "address", l.Addr().String(), "reason", string(s.why()))
	s.Guard.keepReason(s.why())
	s.Guard.Sweep()
	s.Conn.openPort(ctx, "-p", "tcp", "--dport", "80")
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var running sync.WaitGroup
	if a, ok := s.Ring.(interface{ Animate(context.Context) }); ok {
		running.Go(func() { a.Animate(ctx) })
	}
	running.Go(func() { s.watchButton(ctx) })
	if s.why() == ReasonNoWiFi {
		s.Conn.APFor = retryFor
		running.Go(func() { s.goBack(ctx) })
	}
	running.Go(func() { s.Conn.Run(ctx) })
	srv := s.server(0)
	context.AfterFunc(ctx, func() { srv.Close() })
	err = srv.Serve(l)
	cancel()
	running.Wait() // its programs are stopped on its way out
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

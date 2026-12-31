//go:build linux

package panel

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/skip2/go-qrcode"
)

// Page is which of the screens is shown.
type Page int

const (
	PageHome Page = iota
	PageList
	PagePassword
	PagePhone
	PageFlash   // "reinstall?"
	PageInstall // "install this version?"
	PageBusy
	PageAllow // a browser waits
	PageKey   // an uploaded key waits
)

// Net is how the device is on the network.
type Net int

const (
	NetSearching Net = iota
	NetOnline
	NetOwn // its own network is open
	NetOff
)

// View is everything a screen shows.
type View struct {
	Lang    int
	Page    Page
	Net     Net
	SSID    string // the network it is on
	Address string
	OwnName string // what its own network is called
	Found   []string
	Offset  int    // which part of that list is shown
	Chosen  string // the network a password is typed for
	Typed   string
	Reveal  bool
	Shift   bool
	Symbols bool
	Version string
	Older   bool
	Job     string // key of what runs
	Percent int    // or -1
	Note    string // how the last thing ended, or why the device is here
	Bad     bool
	Key     string  // fingerprint of a waiting key
	Phase   float64 // of the ring's breathing, 0 to 1

	NoSystem bool // there is nothing "start normally" would start
	Waiting  bool // a question was put off and can be taken up again
	Held     bool // this page came up by itself just now and takes no touch yet

	Cancelable bool // the job only downloads so far
	Lost       bool // and the network is gone
	Quiet      int  // or nothing has arrived for so many minutes
	Long       bool // an installation that does not end
}

// Hit is a place a touch counts.
type Hit struct {
	ID string
	R  image.Rectangle
}

// ServerAddress is the page's address on the device's own network.
const ServerAddress = "192.168.77.1"

// kind is what a button stands for, which its line and its writing say.
type kind int

const (
	plain kind = iota
	main       // the way to go
	warn       // changes what is on the device
	off        // cannot be had now
)

// Sizes in units, a 480th of the screen's height.
const (
	smallest   = 16.0 // no writing is smaller
	touchable  = 64.0 // the height of what is tapped, keys and header buttons included
	lineFrame  = 0.55 // the strength of a panel's line: 3:1 against the background
	listRows   = 5
	keyGap     = 6.0
	keyTop     = 118.0
	keyStep    = 70.0
	passMargin = 16.0 // the one edge of the password page, on both sides
)

// listPages is how many parts a list of n networks is shown in.
func listPages(n int) int { return max(1, (n+listRows-1)/listRows) }

// labelSize is the size a button's label is written in: smaller until it fits in one line, or two where the
// button is high enough.
func (c *canvas) labelSize(label string, w, h float64) float64 {
	size, most := 18.0, 1
	if h >= 80 {
		size = 24
	}
	if h >= 56 {
		most = 2
	}
	for ; size > smallest; size-- {
		if len(c.lines(lookButton, size, w-20, label)) <= most && c.wordsFit(lookButton, size, w-20, label) {
			break
		}
	}
	return size
}

// rowSize is the one size for the labels of buttons that stand in a row.
func (c *canvas) rowSize(h float64, labels []string, widths []float64) float64 {
	size := math.Inf(1)
	for i, l := range labels {
		size = min(size, c.labelSize(l, widths[i], h))
	}
	return size
}

func (c *canvas) button(id string, x, y, w, h float64, label, sub string, k kind) {
	c.buttonSized(id, x, y, w, h, label, sub, k, c.labelSize(label, w, h))
}

func (c *canvas) buttonSized(id string, x, y, w, h float64, label, sub string, k kind, size float64) {
	tint, line, strength, ink := colCyan, colCyan, lineFrame, colText
	switch k {
	case main:
		strength, ink = 1, colCyan
	case warn:
		tint, line, strength, ink = colAmber, colAmber, 1, colAmber
	case off:
		strength, ink = 0.24, colDim
	}
	c.frame(x, y, w, h, tint, line, strength)
	if k == main { // the way to go has a second line inside
		c.border(c.rect(x, y, w, h).Inset(2*c.hair()), faint(line, 0.6), c.hair())
	}

	lines := c.lines(lookButton, size, w-20, label)
	var under []string
	if sub != "" {
		under = c.lines(lookBody, smallest, w-20, sub)
		under = under[:min(len(under), 2)]
	}
	tall := func() float64 { return float64(len(lines))*size*1.25 + float64(len(under))*smallest*1.3 }
	// With a line under it the label gives way, or the two run into the button's frame.
	for len(under) > 0 && size > smallest && tall()+8 > h-20 {
		size--
		lines = c.lines(lookButton, size, w-20, label)
	}
	height := tall()
	if len(under) > 0 {
		height += 8
	}
	at := y + (h-height)/2 + size
	for _, l := range lines {
		c.text(lookButton, size, x+w/2, at, ink, l, true)
		at += size * 1.25
	}
	at += 6
	for _, l := range under {
		c.text(lookBody, smallest, x+w/2, at, colDim, l, true)
		at += smallest * 1.3
	}
	if c.kinds != nil {
		c.kinds[label] = k
	}
	if id != "" {
		c.hits = append(c.hits, Hit{id, c.rect(x, y, w, h)})
	}
}

// wordsFit is whether no word of s has to be cut to fit w.
func (c *canvas) wordsFit(lk look, size, w float64, s string) bool {
	for _, word := range strings.Fields(s) {
		if c.width(lk, size, word) > w {
			return false
		}
	}
	return true
}

// fit is s on one line of w, ending in "…" where it does not go.
func (c *canvas) fit(lk look, size, w float64, s string) string {
	if c.width(lk, size, s) <= w {
		return s
	}
	for s != "" && c.width(lk, size, s+"…") > w {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return strings.TrimRight(s, " ") + "…"
}

// nameLines is a network's name on one line where it goes at a size that can be read, and otherwise broken
// before its last word, the number of the device's own network, which stays whole.
func (c *canvas) nameLines(lk look, size, w float64, s string) ([]string, float64) {
	for try := size; try >= smallest; try-- {
		if c.width(lk, try, s) <= w {
			return []string{s}, try
		}
	}
	at := strings.LastIndexByte(s, ' ')
	if at < 0 {
		return c.lines(lk, smallest, w, s), smallest
	}
	return append(c.lines(lk, smallest, w, s[:at]), s[at+1:]), smallest
}

// ring is the breathing yellow ring around (cx, cy). Nothing is drawn inside it.
func (c *canvas) ring(cx, cy, radius, phase float64) {
	breath := 0.5 - 0.5*math.Cos(2*math.Pi*phase)
	px, py, r := cx*c.u, cy*c.u, radius*c.u
	wide := (5 + 4*breath) * c.u
	glow := (10 + 16*breath) * c.u
	out := int(r + wide + glow + 2)
	for y := int(py) - out; y <= int(py)+out; y++ {
		for x := int(px) - out; x <= int(px)+out; x++ {
			if !(image.Point{X: x, Y: y}).In(c.img.Rect) {
				continue
			}
			angle := math.Atan2(float64(y)-py, float64(x)-px)
			wobble := 2.5 * c.u * math.Sin(3*angle+2*math.Pi*phase) * (0.4 + 0.6*breath)
			d := math.Abs(math.Hypot(float64(x)-px, float64(y)-py) - r - wobble)
			a := 0.0
			switch {
			case d <= wide/2:
				a = 1
			case d < wide/2+1:
				a = wide/2 + 1 - d
			}
			if g := 1 - (d-wide/2)/glow; d > wide/2 && g > 0 {
				a = max(a, g*g*0.55*(0.5+0.5*breath))
			}
			if a <= 0 {
				continue
			}
			old := c.img.RGBAAt(x, y)
			mix := func(from, to uint8) uint8 { return uint8(float64(from) + (float64(to)-float64(from))*a) }
			c.img.SetRGBA(x, y, color.RGBA{mix(old.R, colYellow.R), mix(old.G, colYellow.G), mix(old.B, colYellow.B), 0xff})
		}
	}
}

// qr draws a code of content in a white square of at most size units, its left edge at x, and returns how
// large the square came out.
func (c *canvas) qr(content string, x, y, size float64) float64 {
	code, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return 0
	}
	bits := code.Bitmap() // with its quiet zone
	n := len(bits)
	cell := int(size*c.u) / n
	if cell < 1 {
		return 0
	}
	x0, y0 := int(x*c.u), int(y*c.u)
	for row := range n {
		for col := range n {
			ink := color.RGBA{0xff, 0xff, 0xff, 0xff}
			if bits[row][col] {
				ink = color.RGBA{0, 0, 0, 0xff}
			}
			draw.Draw(c.img, image.Rect(x0+col*cell, y0+row*cell, x0+(col+1)*cell, y0+(row+1)*cell), image.NewUniform(ink), image.Point{}, draw.Src)
		}
	}
	return float64(cell*n) / c.u
}

// wifiCode is what a phone's camera takes to join an open network.
func wifiCode(ssid string) string {
	esc := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`, `"`, `\"`).Replace(ssid)
	return "WIFI:T:nopass;S:" + esc + ";;"
}

// Render draws v into img and says where it can be touched.
func Render(img *image.RGBA, v View) []Hit { return newCanvas(img, v.Lang).show(v) }

func newCanvas(img *image.RGBA, lang int) *canvas {
	u := float64(img.Rect.Dy()) / 480
	return &canvas{img: img, u: u, w: float64(img.Rect.Dx()) / u, h: 480, lang: lang}
}

func (c *canvas) show(v View) []Hit {
	background(c.img)
	switch v.Page {
	case PageList:
		c.list(v)
	case PagePassword:
		c.password(v)
	case PagePhone:
		c.phone(v)
	case PageFlash:
		c.ask(v, say(v.Lang, "flash_ask"), "", "yes", "no", say(v.Lang, "yes"), say(v.Lang, "no"))
	case PageInstall:
		text := fmt.Sprintf(say(v.Lang, "install_ask"), v.Version)
		if v.Older {
			text += " " + say(v.Lang, "older")
		}
		c.ask(v, text, "", "install", "discard", say(v.Lang, "yes"), say(v.Lang, "discard"))
	case PageAllow:
		c.ask(v, say(v.Lang, "allow_ask"), "", "allow", "later", say(v.Lang, "allow"), say(v.Lang, "not_now"))
	case PageKey:
		c.ask(v, say(v.Lang, "key_ask"), v.Key, "allow", "later", say(v.Lang, "allow"), say(v.Lang, "not_now"))
	case PageBusy:
		c.busy(v)
	default:
		c.home(v)
	}
	return c.hits
}

// head is the name at the upper left, with what the page is for beside it.
func (c *canvas) head(title string) {
	c.text(lookName, 28, 24, 49, colCyan, "Reverbox", false)
	c.text(lookKicker, smallest, 24+c.width(lookName, 28, "Reverbox")+16, 49, colDim, title, false)
}

// top draws the buttons at the upper right: the page's own, and beside it what waits.
func (c *canvas) top(v View, id, label string, waiting bool) {
	c.button(id, c.w-164, 8, 140, touchable, label, "", plain)
	if waiting && v.Waiting {
		c.button("waiting", c.w-164-232, 8, 220, touchable, say(v.Lang, "waiting"), "", warn)
	}
}

// The note's place on a page: its writing, and how many lines it may take.
const (
	noteSize  = smallest
	noteLines = 3
)

func (c *canvas) note(v View, y float64) {
	if v.Note == "" {
		return
	}
	col := colText
	if v.Bad {
		col = colAmber
	}
	c.para(lookBody, noteSize, 24, y, c.w-48, col, v.Note, noteLines, true)
}

// labelled writes a small heading in capitals with its value under it, and returns the place below both.
func (c *canvas) labelled(x, y, w float64, label, value string, size float64, most int) float64 {
	c.text(lookKicker, smallest, x, y, colDim, label, false)
	return c.para(lookStrong, size, x, y+28, w, colText, value, most, false)
}

func (c *canvas) home(v View) {
	c.head(say(v.Lang, "mode"))
	c.top(v, "lang", say(v.Lang, "other_lang"), true)
	left, right := c.w*0.29, c.w*0.36
	column := left - 24

	code, hint := "", ""
	var y float64
	switch v.Net {
	case NetOnline:
		y = c.labelled(24, 94, column, say(v.Lang, "its_wifi"), v.SSID, 19, 2)
		y = c.labelled(24, y+4, column, say(v.Lang, "address"), v.Address, 18, 1)
		code, hint = "http://"+v.Address, say(v.Lang, "scan_open")
	case NetOwn:
		c.text(lookKicker, smallest, 24, 94, colDim, say(v.Lang, "own_wifi"), false)
		lines, size := c.nameLines(lookStrong, 19, column, v.OwnName)
		y = 122
		for _, l := range lines {
			c.text(lookStrong, size, 24, y, colText, l, false)
			y += size * 1.3
		}
		y = c.labelled(24, y+4, column, say(v.Lang, "address"), ServerAddress, 18, 1)
		code, hint = wifiCode(v.OwnName), say(v.Lang, "scan_join")
	}
	if code != "" {
		top := y - 6
		side := c.qr(code, 24, top, min(column, 390-top))
		c.text(lookBody, smallest, 24, top+side+21, colDim, hint, false)
	} else {
		// Without a network the place says what is going on and what to do first. The device's own network is
		// not open yet, so nothing is said of it that a phone would look for.
		help := "help_off"
		if v.Net == NetSearching {
			help = "help_search"
		}
		const size, top = 20.0, 90.0
		lines := c.lines(lookBody, size, column-28, say(v.Lang, help))
		tall := float64(len(lines))*size*1.3 + 28
		c.frame(24, top, column, tall, colCyan, colCyan, lineFrame)
		c.fill(c.rect(24, top, 3, tall), colCyan)
		c.corner(24, top, column, tall)
		c.para(lookBody, size, 40, top+14+size, column-28, colText, say(v.Lang, help), 0, false)
	}

	mid := left + (c.w-left-right)/2
	radius := min((c.w-left-right)/2-34, 112)
	c.ring(mid, 220, radius, v.Phase)
	state := []string{"search", "online", "ap", "offline"}[v.Net]
	c.text(lookKicker, smallest, mid, 220+radius+56, colDim, say(v.Lang, state), true)

	x := c.w - right
	w := right - 24
	wifi, flash, restart := main, warn, plain
	if v.Net == NetOnline {
		wifi, restart = plain, main
		if v.NoSystem { // then the firmware is what to do, and a normal start leads back here
			flash, restart = main, plain
		}
	}
	c.button("wifi", x, 80, w, 120, say(v.Lang, "wifi"), say(v.Lang, "wifi_sub"), wifi)
	if v.Net == NetOnline {
		c.button("flash", x, 212, w, 120, say(v.Lang, "flash"), say(v.Lang, "flash_sub"), flash)
	} else {
		c.button("", x, 212, w, 120, say(v.Lang, "flash"), say(v.Lang, "flash_offline"), off)
	}
	half := (w - 10) / 2
	size := c.rowSize(touchable, []string{say(v.Lang, "phone"), say(v.Lang, "restart")}, []float64{half, half})
	c.buttonSized("phone", x, 344, half, touchable, say(v.Lang, "phone"), "", plain, size)
	c.buttonSized("restart", x+half+10, 344, half, touchable, say(v.Lang, "restart"), "", restart, size)
	c.note(v, 432)
}

func (c *canvas) list(v View) {
	c.head(say(v.Lang, "pick"))
	c.top(v, "back", say(v.Lang, "back"), false)
	if len(v.Found) == 0 {
		c.para(lookBody, 22, 24, 200, c.w-48, colText, say(v.Lang, "none_found"), 3, true)
	}
	for row := range listRows {
		i := v.Offset*listRows + row
		if i >= len(v.Found) {
			break
		}
		y := 80 + float64(row)*64
		c.frame(24, y, c.w-48, 58, colCyan, colCyan, lineFrame)
		c.text(lookStrong, 22, 44, y+37, colText, c.lines(lookStrong, 22, c.w-96, v.Found[i])[0], false)
		c.hits = append(c.hits, Hit{"net:" + strconv.Itoa(i), c.rect(24, y, c.w-48, 58)})
	}
	const bottom, wide = 402.0, 280.0
	pages := listPages(len(v.Found))
	if pages == 1 {
		c.button("phone", c.w/2-wide/2, bottom, wide, touchable, say(v.Lang, "phone"), "", plain)
		return
	}
	more := fmt.Sprintf("%s (%d/%d)", say(v.Lang, "more"), v.Offset+1, pages)
	size := c.rowSize(touchable, []string{say(v.Lang, "phone"), more}, []float64{wide, wide})
	c.buttonSized("phone", c.w/2-wide-10, bottom, wide, touchable, say(v.Lang, "phone"), "", plain, size)
	c.buttonSized("more", c.w/2+10, bottom, wide, touchable, more, "", main, size)
}

// Keys are the keyboard's rows: printable ASCII, which is what a Wi-Fi password is made of. Others are typed
// on the phone. The signs stand eight to a row, so that each is wide enough for a finger.
func Keys(lang int, symbols, shift bool) []string {
	rows := []string{"1234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm"}
	if lang == German {
		rows[1], rows[3] = "qwertzuiop", "yxcvbnm"
	}
	if symbols {
		return []string{"!\"#$%&'(", ")*+,-./:", ";<=>?@[\\", "]^_`{|}~"}
	}
	if shift {
		for i := range rows {
			rows[i] = strings.ToUpper(rows[i])
		}
	}
	return rows
}

func (c *canvas) password(v View) {
	left, wide := passMargin, c.w-2*passMargin
	right := left + wide

	label := say(v.Lang, "password_for")
	c.text(lookKicker, smallest, left, 22, colDim, label, false)
	at := left + c.width(lookKicker, smallest, label) + 12
	c.text(lookStrong, 20, at, 23, colCyan, c.lines(lookStrong, 20, right-at, v.Chosen+" ")[0], false)
	// What went wrong has its own line, under the network it is about.
	if v.Note != "" {
		col := colText
		if v.Bad {
			col = colAmber
		}
		c.text(lookBody, smallest, left, 42, col, c.fit(lookBody, smallest, wide, v.Note), false)
	}

	const reveals = 140.0
	c.frame(left, 48, wide-reveals-8, touchable, colCyan, colCyan, lineFrame)
	shown := v.Typed
	if !v.Reveal {
		shown = strings.Repeat("•", utf8.RuneCountInString(v.Typed))
	}
	for c.width(lookBody, 26, shown) > wide-reveals-56 {
		_, n := utf8.DecodeRuneInString(shown)
		shown = shown[n:]
	}
	c.text(lookBody, 26, left+16, 89, colText, shown+"|", false)
	reveal := "show"
	if v.Reveal {
		reveal = "hide"
	}
	c.button("reveal", right-reveals, 48, reveals, touchable, say(v.Lang, reveal), "", plain)

	// Every row reaches from the one edge to the other.
	for i, row := range Keys(v.Lang, v.Symbols, v.Shift) {
		keys := []rune(row)
		const extra = 1.4 // shift and delete, in keys
		units, boxes := float64(len(keys)), len(keys)
		shift := i == 3 && !v.Symbols
		if i == 3 {
			units, boxes = units+extra, boxes+1
		}
		if shift {
			units, boxes = units+extra, boxes+1
		}
		unit := (wide - keyGap*float64(boxes-1)) / units
		x, y := left, keyTop+float64(i)*keyStep
		if shift {
			k := plain
			if v.Shift {
				k = main
			}
			c.button("shift", x, y, extra*unit, touchable, "↑", "", k)
			x += extra*unit + keyGap
		}
		for n, k := range keys {
			w := unit
			if i < 3 && n == len(keys)-1 {
				w = right - x // or the sum of the parts ends a pixel short
			}
			c.key("key:"+string(k), x, y, w, touchable, string(k))
			x += w + keyGap
		}
		if i == 3 {
			c.button("del", x, y, right-x, touchable, "←", "", plain)
		}
	}

	y := keyTop + 4*keyStep
	layer := "?#+"
	if v.Symbols {
		layer = "abc"
	}
	join := off
	id := ""
	if len(v.Typed) >= 8 { // a shorter password is none, and an open network never comes here
		join, id = main, "join"
	}
	room := wide - 3*8
	widths := []float64{room * 0.17, room * 0.12, room * 0.40, room * 0.31}
	labels := []string{say(v.Lang, "back"), layer, say(v.Lang, "space"), say(v.Lang, "connect")}
	size := c.rowSize(touchable, labels, widths)
	x := left
	c.buttonSized("back", x, y, widths[0], touchable, labels[0], "", plain, size)
	x += widths[0] + 8
	c.buttonSized("sym", x, y, widths[1], touchable, labels[1], "", plain, size)
	x += widths[1] + 8
	c.buttonSized("key: ", x, y, widths[2], touchable, labels[2], "", plain, size)
	x += widths[2] + 8
	c.buttonSized(id, x, y, right-x, touchable, labels[3], "", join, size)
}

func (c *canvas) key(id string, x, y, w, h float64, label string) {
	c.frame(x, y, w, h, colCyan, colCyan, lineFrame)
	c.text(lookBody, 28, x+w/2, y+h/2+10, colText, label, true)
	c.hits = append(c.hits, Hit{id, c.rect(x, y, w, h)})
}

func (c *canvas) phone(v View) {
	c.head(say(v.Lang, "phone"))
	c.top(v, "back", say(v.Lang, "back"), true)
	x := 340.0
	w := c.w - x - 24
	switch v.Net {
	case NetOnline:
		c.qr("http://"+v.Address, 24, 90, 290)
		y := c.para(lookBody, 22, x, 140, w, colText, say(v.Lang, "phone_net"), 3, false)
		y = c.para(lookStrong, 26, x, y+10, w, colCyan, "http://"+v.Address, 2, false)
		c.para(lookBody, 18, x, y+30, w, colDim, say(v.Lang, "phone_3"), 3, false)
	case NetOwn:
		c.qr(wifiCode(v.OwnName), 24, 90, 290)
		y := c.para(lookBody, 22, x, 116, w, colText, say(v.Lang, "phone_1"), 3, false)
		lines, size := c.nameLines(lookStrong, 26, w, v.OwnName)
		y += 6
		for _, l := range lines {
			c.text(lookStrong, size, x, y, colCyan, l, false)
			y += size * 1.3
		}
		y = c.para(lookBody, 22, x, y+18, w, colText, say(v.Lang, "phone_2"), 2, false)
		y = c.para(lookStrong, 26, x, y+6, w, colCyan, "http://"+ServerAddress, 2, false)
		c.para(lookBody, 18, x, y+22, w, colDim, say(v.Lang, "phone_3"), 3, false)
	default:
		c.ring(c.w/2, 230, 90, v.Phase)
		c.para(lookBody, 22, 24, 390, c.w-48, colText, say(v.Lang, "opening"), 2, true)
	}
	c.note(v, 432)
}

// ask is a question with two answers: the one that changes nothing on the left and marked as the way to go,
// the other one, on the right, in the colour of what warns. A question that came up by itself shows them as
// not yet there.
func (c *canvas) ask(v View, text, detail, yes, no, yesLabel, noLabel string) {
	c.head(say(v.Lang, "mode"))
	const detailSize, noteTop = 24.0, 282.0
	bottom := 326.0
	if v.Note != "" {
		bottom = noteTop - 24
	}
	room := c.w - 120
	size := 28.0
	var last float64
	for ; ; size-- {
		last = 82 + size + float64(len(c.lines(lookBody, size, room, text))-1)*size*1.3
		if detail != "" {
			last += detailSize*1.3 + 8
		}
		if last <= bottom || size <= 18 {
			break
		}
	}
	y := c.para(lookBody, size, 60, 82+size, room, colText, text, 0, true)
	if detail != "" {
		c.para(lookStrong, detailSize, 60, y+8, room, colCyan, detail, 1, true)
	}
	if v.Note != "" {
		c.note(v, noteTop)
	}
	safe, other := main, warn
	if v.Held {
		safe, other, yes, no = off, off, "", ""
	}
	w := (c.w - 72) / 2
	sized := c.rowSize(110, []string{noLabel, yesLabel}, []float64{w, w})
	c.buttonSized(no, 24, 340, w, 110, noLabel, "", safe, sized)
	c.buttonSized(yes, 48+w, 340, w, 110, yesLabel, "", other, sized)
}

func (c *canvas) busy(v View) {
	c.head(say(v.Lang, "mode"))
	c.ring(c.w/2, 168, 72, v.Phase)
	text := say(v.Lang, "busy_"+v.Job)
	if v.Percent >= 0 {
		text += fmt.Sprintf("  %d %%", v.Percent)
	}
	c.para(lookStrong, 26, 24, 300, c.w-48, colText, text, 1, true)

	below, col := "", colAmber
	switch {
	case v.Lost:
		below = say(v.Lang, "lost")
	case v.Cancelable && v.Quiet >= 1:
		below = fmt.Sprintf(say(v.Lang, "quiet"), v.Quiet)
	case v.Cancelable:
		below, col = say(v.Lang, "safe_to_cancel"), colDim
	case v.Long:
		below = say(v.Lang, "long")
	case v.Job == "install" || v.Job == "restore":
		below = say(v.Lang, "keep_plugged")
	}
	c.para(lookBody, 18, 60, 336, c.w-120, col, below, 3, true)
	if v.Cancelable {
		id, k := "cancel", plain
		if v.Held {
			id, k = "", off
		}
		c.button(id, c.w/2-140, 398, 280, touchable, say(v.Lang, "cancel"), "", k)
	}
}

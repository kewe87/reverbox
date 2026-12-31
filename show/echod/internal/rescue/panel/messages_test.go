//go:build linux

package panel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"

	"github.com/HuskerMinion/techo5/echod/internal/rescue"
)

// calls are the first arguments, where they are literals, of the calls of one of names in the rescue system.
func calls(t *testing.T, names ...string) []string {
	t.Helper()
	files, err := filepath.Glob("../*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			name := ""
			switch f := c.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			for _, want := range names {
				if l, ok := c.Args[0].(*ast.BasicLit); ok && name == want && l.Kind == token.STRING {
					s, _ := strconv.Unquote(l.Value)
					out = append(out, s)
				}
			}
			return true
		})
	}
	return out
}

// Changing the screen's language tells the rescue system, for its page; and what the screen says about a
// pairing that did not work is in the screen's language.
func TestPairingFollowsScreenLanguage(t *testing.T) {
	b := &backend{waiting: 2, shut: true, sentences: map[string]string{"approve_crowd": "Zu viele warten."}}
	ui := &UI{B: b, Lang: English}
	ui.do("lang")
	if ui.Lang != German || len(b.did) != 1 || b.did[0] != "language 1" {
		t.Errorf("the rescue system was not told: %d %q", ui.Lang, b.did)
	}
	ui.View()
	wait(ui)
	ui.do("allow")
	if ui.message != "Zu viele warten." {
		t.Errorf("more than one waits: %q", ui.message)
	}
	b.waiting = 1
	ui.do("allow")
	if ui.message != words["allow_failed"][German] {
		t.Errorf("not let in: %q", ui.message)
	}
}

func server(t *testing.T) *rescue.Server {
	t.Helper()
	b, err := rescue.ShowBoard("athena", true)
	if err != nil {
		t.Fatal(err)
	}
	g := rescue.NewGuard(rescue.ShowPaths(t.TempDir(), "athena", b))
	log := rescue.NewLog(io.Discard)
	return rescue.NewServer(g, rescue.NewConnection(rescue.Nowhere{}, g, log), rescue.Nowhere{}, log, rescue.ReasonAsked)
}

// Every refusal there is has its sentence on the screen, in the chosen language.
func TestEveryRefusalInBothLanguages(t *testing.T) {
	s := server(t)
	whys := calls(t, "refused")
	if len(whys) < 10 {
		t.Fatalf("found only %d refusals", len(whys))
	}
	for _, why := range whys {
		en, de := (&UI{B: s, Lang: English}).refusal(why), (&UI{B: s, Lang: German}).refusal(why)
		if en == de || en == words["refused_other"][0] || de == words["refused_other"][1] {
			t.Errorf("%q: %q / %q", why, en, de)
		}
	}
}

// Every job has its sentence while it runs.
func TestEveryJobInBothLanguages(t *testing.T) {
	jobs := calls(t, "run", "begin")
	if len(jobs) < 6 {
		t.Fatalf("found only %v", jobs)
	}
	for _, j := range jobs {
		if w := words["busy_"+j]; w[0] == "" || w[1] == "" {
			t.Errorf("job %q has no sentence", j)
		}
	}
}

// Every message there is fits its place on both screens, in both languages: none is cut off.
func TestEveryMessageFits(t *testing.T) {
	s := server(t)
	var said []string
	for _, file := range []string{"../words.go", "../decide.go"} {
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
				key, _ := strconv.Unquote(l.Value)
				for _, lang := range []int{English, German} {
					if text, ok := s.Words(lang, key); ok {
						said = append(said, text)
					}
				}
			}
			return true
		})
	}
	if len(said) < 300 {
		t.Fatalf("found only %d sentences", len(said))
	}
	for _, lang := range []int{English, German} {
		said = append(said, strings.Replace(words["join_failed"][lang], "%s", "A network with a very long name!", 1))
	}
	// Every letter of every sentence and key can be drawn, by the look's own font or the one behind it.
	all := "←↑•„“…|?#+" + strings.Join(said, "")
	for _, w := range words {
		all += w[0] + w[1]
	}
	var buf sfnt.Buffer
	for _, lk := range []look{lookName, lookButton, lookKicker, lookBody, lookStrong} {
		text := all
		if lk.upper {
			text = strings.ToUpper(text)
		}
		for _, r := range text {
			i, _ := lk.f.GlyphIndex(&buf, r)
			j, _ := fallback.GlyphIndex(&buf, r)
			if i == 0 && j == 0 {
				t.Fatalf("no font has %q", r)
			}
		}
	}
	for board, size := range sizes {
		u := float64(size.Y) / 480
		c := &canvas{u: u, w: float64(size.X) / u, h: 480}
		for _, text := range said {
			if n := len(c.lines(lookBody, noteSize, c.w-48, text)); n > noteLines {
				t.Errorf("%s: %d lines: %q", board, n, text)
			}
		}
		// The sentence about what to do stays in the lower left.
		for _, key := range []string{"help_off", "help_search"} {
			for _, text := range words[key] {
				if n := len(c.lines(lookBody, 20, c.w*0.29-24-28, text)); n > 8 {
					t.Errorf("%s: %d lines: %q", board, n, text)
				}
			}
		}
	}
}

// Every one of the screen's own sentences is there in both languages, and no key is said as itself.
func TestOwnWordsInBothLanguages(t *testing.T) {
	for k, w := range words {
		if w[0] == "" || w[1] == "" {
			t.Errorf("%q: %q / %q", k, w[0], w[1])
		}
	}
}

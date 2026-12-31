//go:build linux

package rescue

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// messageKeys are the keys the program's own code names: every literal that reads like one, and for every
// job the sentence for when it failed.
func messageKeys(t *testing.T) (keys, jobs []string) {
	t.Helper()
	like := regexp.MustCompile(`^(err|done|why|key)_[a-z0-9_]+$|^(busy|staged|offered|joining|restarting|fetch_offline)$`)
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
				if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING && like.MatchString(s) {
					keys = append(keys, s)
				}
			case *ast.CallExpr:
				f, ok := n.Fun.(*ast.SelectorExpr)
				if ok && (f.Sel.Name == "run" || f.Sel.Name == "begin") && len(n.Args) > 0 {
					if l, ok := n.Args[0].(*ast.BasicLit); ok && l.Kind == token.STRING {
						s, _ := strconv.Unquote(l.Value)
						jobs = append(jobs, s)
					}
				}
			}
			return true
		})
	}
	for _, j := range jobs {
		keys = append(keys, "err_"+j)
	}
	slices.Sort(keys)
	slices.Sort(jobs)
	return slices.Compact(keys), slices.Compact(jobs)
}

// said is what the screen shows as its note, in both languages.
func said(s *Server) (en, de string) {
	en, _ = s.Note(0)
	de, _ = s.Note(1)
	return en, de
}

// Every message there is, forced onto a Show's screen: it comes in the chosen language.
func TestEveryMessageInBothLanguages(t *testing.T) {
	g, log := show(t, "athena"), NewLog(io.Discard)
	s := NewServer(g, NewConnection(Nowhere{}, g, log), Nowhere{}, log, ReasonAsked)
	keys, jobs := messageKeys(t)
	if len(keys) < 40 || len(jobs) < 6 {
		t.Fatalf("found only %d keys and %d jobs", len(keys), len(jobs))
	}
	for k := range words {
		keys = append(keys, k)
	}
	for k := range screenWords {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// German words that are the English ones.
	same := map[string]bool{"kind_system": true, "ready_version": true, "slot": true}
	// Read like a key and is none: wpa_supplicant's setting, and the reason that only puts the previous image
	// back and is never said (decide.go).
	keys = slices.DeleteFunc(keys, func(k string) bool { return k == "key_mgmt" || k == string(ReasonTrialBack) })
	for _, k := range slices.Compact(keys) {
		w, ok := words[k]
		if !ok {
			t.Errorf("%q has no words", k)
			continue
		}
		if o, ok := screenWords[k]; ok {
			w = o
		}
		s.note = note{key: k}
		en, de := said(s)
		if en != w[0] || de != w[1] || en == "" || de == "" {
			t.Errorf("%q is said as %q and %q", k, en, de)
		}
		if en == de && !same[k] {
			t.Errorf("%q is the same in both languages: %q", k, en)
		}
		// A screen has no ring and no button with a dot.
		for _, no := range []string{"action button", "Aktionstaste", "with the dot", "mit dem Punkt", "the ring", "der Ring", "Der Ring", "press the button", "drücke die Taste", "Tastendruck", "the button"} {
			if strings.Contains(en, no) || strings.Contains(de, no) {
				t.Errorf("%q speaks of %q on a device with a screen: %q / %q", k, no, en, de)
			}
		}
	}

	// Why it is here, while nothing has happened.
	for _, r := range []Reason{ReasonAsked, ReasonNoWiFi, ReasonTries, ReasonNoSystem, ReasonNoImage, ReasonUnread, ReasonNoPrev, ReasonMisc, ReasonWrite, ReasonFixed} {
		s.note, s.Reason = note{}, r
		want := words[string(r)]
		if o, ok := screenWords[string(r)]; ok {
			want = o
		}
		if en, de := said(s); de == "" || de != want[1] || en == de {
			t.Errorf("reason %q: %q / %q", r, en, de)
		}
	}

	// Every job that fails, and every fault that has a sentence of its own.
	faults := []error{errors.New("something else"), errManifest, errFile, errKernel, errBoard, errRoom, ErrNoStore, ErrReadBack,
		errUnsureDate, errNoImage, errLink, errRedirect, errAddress, errCertTime, errCert, errNoRelease, errNoneHere, errReach, errTwice}
	for _, job := range jobs {
		for _, fault := range faults {
			if !s.begin(job) {
				t.Fatal("busy")
			}
			s.end("", fault)
			if en, de := said(s); de == "" || en == de {
				t.Errorf("%s failing with %v: %q / %q", job, fault, en, de)
			}
		}
	}
}

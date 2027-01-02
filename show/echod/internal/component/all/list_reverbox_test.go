//go:build reverbox

package all

import (
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// leftOut is what all.go imports and all_reverbox.go does not.
var leftOut = []string{
	"feature/assistant",
	"feature/babymon",
	"feature/clockdisplay",
	"feature/deck",
	"feature/netbird",
	"feature/remote",
	"feature/share",
	"feature/tessera",
	"feature/ultrasound",
	"feature/wallclock",
}

// imports is what a file of this package imports, without the module's path.
func imports(t *testing.T, file string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, i := range f.Imports {
		p, err := strconv.Unquote(i.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		_, p, _ = strings.Cut(p, "/internal/")
		out = append(out, p)
	}
	return out
}

func TestReverboxListFollowsTheOriginal(t *testing.T) {
	want := imports(t, "all.go")
	for _, p := range leftOut {
		if !slices.Contains(want, p) {
			t.Errorf("%s is named as left out, but all.go does not import it", p)
		}
	}
	want = slices.DeleteFunc(want, func(p string) bool { return slices.Contains(leftOut, p) })
	// A panel has all_reverbox_panel.go's besides.
	got := append(imports(t, "all_reverbox.go"), imports(t, "all_reverbox_panel.go")...)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("all_reverbox.go and all_reverbox_panel.go\n got: %s\nwant: %s", strings.Join(got, " "), strings.Join(want, " "))
	}
}

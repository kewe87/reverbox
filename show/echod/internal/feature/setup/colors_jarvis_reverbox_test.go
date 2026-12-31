//go:build reverbox && !dot && !spot && !panel

package setup

import (
	"math"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// luminance is a "#rrggbb" color's relative luminance.
func luminance(t *testing.T, hex string) float64 {
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		t.Fatal(err)
	}
	channel := func(c uint64) float64 {
		s := float64(c&0xff) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(v>>16) + 0.7152*channel(v>>8) + 0.0722*channel(v)
}

// With the Jarvis skin the page wears its colors, amber for warnings, each readable on the ground,
// and asks the network for no font.
func TestJarvisPageColors(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	head(w)
	page := w.Body.String()
	for _, want := range []string{"--bg:#05080c", "--accent:#4fd8ff", "--bad:#ffb547"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %s", want)
		}
	}
	if strings.Contains(page, "@font-face") || strings.Contains(page, "@import") || strings.Contains(page, "fonts.googleapis") {
		t.Error("the page asks for a font")
	}
	ground := luminance(t, "#05080c")
	for _, c := range []string{"#4fd8ff", "#e6f6ff", "#8fb4c6", "#ffb547", "#8bc34a", "#64b5f6"} {
		if ratio := (luminance(t, c) + 0.05) / (ground + 0.05); ratio < 4.5 {
			t.Errorf("%s reads at %.1f:1", c, ratio)
		}
	}
}

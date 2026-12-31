//go:build reverbox

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// What the Reverbox edition does not carry stays out of the program. A part is either not linked at all,
// or, where shared code still names it, is a placeholder: nothing in it but doc.go and *_reverbox.go.
//
// Two parts that were to go are still linked: feature/dashboard, which holds the streamed dashboard and
// the pictures of the weather radar beside the drawn one, and lib/answerfilter, which the add-ons'
// answers go through.
var (
	notLinked = []string{
		"lib/llm", "lib/mcp", "lib/realtime",
		"feature/vendorwake", "feature/vendorwake/elfread", "feature/vendorwake/keywords",
		"feature/vendorwake/sandbox",
		"feature/share", "feature/wallclock", "lib/agt", "lib/rfcomm", "feature/netbird",
		"feature/ultrasound", "feature/clockdisplay", "feature/zigbee", "lib/spinel", "lib/deckwire",
		"lib/obsws",
	}
	placeholders = []string{
		"feature/assistant", "feature/babymon", "feature/deck", "feature/remote", "feature/tessera",
	}
)

func TestLeftOutPartsAreNotLinked(t *testing.T) {
	for _, tags := range []string{"reverbox", "panel,reverbox"} {
		cmd := exec.Command("go", "list", "-deps", "-tags", tags, "-f", `{{.ImportPath}} {{join .GoFiles " "}}`, ".")
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm", "GOARM=7", "CGO_ENABLED=0")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list: %v", err)
		}
		linked := map[string][]string{}
		for line := range strings.Lines(string(out)) {
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			if _, p, ok := strings.Cut(f[0], "github.com/HuskerMinion/techo5/echod/internal/"); ok {
				linked[p] = f[1:]
			}
		}
		if len(linked["feature/voice"]) == 0 {
			t.Fatalf("%s: the list is not of the program: %d packages", tags, len(linked))
		}
		for _, p := range notLinked {
			if _, ok := linked[p]; ok {
				t.Errorf("%s: %s is linked", tags, p)
			}
		}
		for _, p := range placeholders {
			for _, file := range linked[p] {
				if file != "doc.go" && !strings.HasSuffix(file, "_reverbox.go") {
					t.Errorf("%s: %s is more than a placeholder: %s", tags, p, file)
				}
			}
		}
	}
}

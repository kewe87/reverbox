//go:build reverbox

package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// What the Reverbox edition does not carry stays out of the program. A part is either not linked at all,
// or, where shared code still names it, is a placeholder: nothing in it but stand-ins. This is the build
// of the Echo without a screen (the dot tag).
var (
	notLinked = []string{
		"lib/llm", "lib/mcp", "lib/realtime",
		"feature/assistant", "feature/deck", "feature/remote", "feature/tessera", "feature/cast",
		"feature/vendorwake", "feature/vendorwake/elfread", "feature/vendorwake/extract",
		"feature/vendorwake/extractproto", "feature/vendorwake/keywords", "feature/vendorwake/rangefeed",
		"feature/vendorwake/sandbox", "feature/vendorwake/upload",
		"feature/share", "feature/wallclock", "lib/agt", "lib/rfcomm", "feature/netbird",
		"feature/ultrasound", "feature/clockdisplay", "feature/zigbee", "lib/spinel", "lib/deckwire",
		"lib/obsws",
	}
	placeholders = []string{"feature/babymon", "feature/snapcast", "feature/tailscale"}
	// A package that stays, without the files of what is left out of it.
	leftOutFiles = map[string]string{"feature/streaming": "spotify.go"}
)

func TestLeftOutPartsAreNotLinked(t *testing.T) {
	const tags = "dot,reverbox"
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
		t.Fatalf("the list is not of the program: %d packages", len(linked))
	}
	for _, p := range notLinked {
		if _, ok := linked[p]; ok {
			t.Errorf("%s is linked", p)
		}
	}
	for _, p := range placeholders {
		for _, file := range linked[p] {
			if file != "doc.go" && !strings.HasSuffix(file, "_reverbox.go") && !strings.HasSuffix(file, "_dot.go") {
				t.Errorf("%s is more than a placeholder: %s", p, file)
			}
		}
	}
	for p, file := range leftOutFiles {
		if slices.Contains(linked[p], file) {
			t.Errorf("%s has %s", p, file)
		}
	}
}

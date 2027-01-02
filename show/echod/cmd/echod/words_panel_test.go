//go:build reverbox && panel

package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The panel says Reverbox: no text of the program names TECHO5 to a person, but for what kept lists.
// A text put through lib/brand is rewritten there, and lib/locale's catalogs have a test of their own.
//
// kept is what may stay, by file and by a piece of the text, with why.
var kept = map[string]map[string]string{
	// The maker in Home Assistant, which the blueprints select devices by, and the name a panel set up
	// before keeps (layout/device_panel_reverbox.go).
	"internal/layout/build.go":                 {"TECHO5": "the default name"},
	"internal/layout/device_panel.go":          {"TECHO5": "the project's maker"},
	"internal/layout/device_panel_reverbox.go": {"TECHO5": "the old name"},

	// Code of an Echo's own system, which a panel never runs: its updates come with the app.
	"internal/update/custom.go":             {"TECHO5 custom manifest": "a signature's domain"},
	"internal/update/trust.go":              {"TECHO5 add-on catalog": "a signature's domain"},
	"internal/update/delta_linux.go":        {"TECHO5": "an Echo's update"},
	"internal/update/inplace_linux.go":      {"TECHO5": "an Echo's update"},
	"internal/update/migrate618.go":         {"TECHO5": "an Echo's update"},
	"internal/update/slots_linux.go":        {"TECHO5": "an Echo's update"},
	"internal/update/kernel/image.go":       {"TECHO5": "an Echo's kernel"},
	"internal/update/kernel/kernel.go":      {"TECHO5": "an Echo's kernel"},
	"internal/update/kernel/restore618.go":  {"TECHO5": "an Echo's kernel"},
	"internal/update/kernel/uboot.go":       {"TECHO5": "an Echo's boot loader"},
	"internal/feature/firmware/makeroom.go": {"Fire OS": "an Echo's storage"},
	"internal/hardware/speaker/speaker.go":  {"TECHO5's shelves": "a log line, with a driver tuning only"},
	"internal/lib/bluez/ourplayer.go":       {"TECHO5": "BlueZ, not Android"},
	"internal/lib/crashreport/store.go":     {"TECHO5 crash report": "no crash reports on Android"},
	"internal/lib/wifi/address.go":          {"How wlan0 gets": "a Linux image's file"},
	// A panel serves no camera stream.
	"internal/feature/camstream/onvif.go": {"TECHO5": "no camera stream"},
	"internal/feature/camstream/rtsp.go":  {"TECHO5": "no camera stream"},
	"internal/lib/onvifback/onvifback.go": {"User-Agent": "a protocol header"},

	// The command line, which the app has none of.
	"internal/cli/echod/kernel.go": {"TECHO5": "command line"},
	"internal/cli/echod/run.go":    {"TECHO5_RESCUE": "a variable's name"},
	"internal/cli/echod/wake.go":   {"TECHO5_WAKE_FRONTEND": "command line"},
	"internal/cli/echod/watch.go":  {"TECHO5_RESCUE": "a variable's name"},

	// Names programs go by: variables, firewall chains, protocol elements.
	"internal/asp/descriptor.go":                  {"TECHO5_ASP_STATE": "a variable's name"},
	"pkg/addonapi/sandbox.go":                     {"TECHO5_ADDON_": "a variable's name"},
	"pkg/addonapi/stdio.go":                       {"TECHO5_ADDON_": "a variable's name"},
	"pkg/addonapi/wire.go":                        {"TECHO5_ADDON_": "a variable's name"},
	"internal/feature/addons/manager.go":          {"TECHO5_ADDON": "a variable's name"},
	"internal/feature/addons/firewall.go":         {"TECHO5-ADDON": "a firewall chain"},
	"internal/feature/detect/backends.go":         {"TECHO5_WAKE_FRONTEND": "a variable's name"},
	"internal/feature/detect/stopfront.go":        {"TECHO5_WAKE_FRONTEND": "a variable's name"},
	"internal/feature/web/https_door.go":          {"TECHO5-WEBTLS": "a firewall chain"},
	"internal/feature/web/tailnet_guard.go":       {"TECHO5-TSGUARD": "a firewall chain"},
	"internal/feature/portal/plan.go":             {"TECHO5-AP-": "a firewall chain"},
	"internal/feature/streaming/airplay2_door.go": {"TECHO5-AP2": "a firewall chain"},
	"internal/feature/dlna/events.go":             {"X_TECHO5_": "a protocol element", "X-TECHO5-": "a protocol header"},
	"internal/feature/dlna/http.go":               {"X_TECHO5_Request": "a protocol element"},
	"internal/feature/dlna/ssdp.go":               {"UPnP/1.0": "a protocol header"},

	// Who asks an outside service, which is no text for a person: the program is still TECHO5's.
	"internal/lib/radiobrowser/radiobrowser.go": {"TECHO5/": "user agent"},
	"internal/lib/useragent/useragent.go":       {"TECHO5/": "user agent"},
	"internal/lib/lyrics/lyrics.go":             {"TECHO5 (github.com": "user agent"},
	"internal/lib/openmeteo/openmeteo.go":       {"TECHO5 (github.com": "user agent"},
	"internal/lib/radiometa/radiometa.go":       {"TECHO5/": "user agent"},
	"internal/feature/home/calendar_ical.go":    {"TECHO5 (github.com": "user agent"},
	"internal/feature/home/radar.go":            {"TECHO5 (https://github.com": "user agent"},

	// TECHO5's own add-on catalog, which the device offers under that name: its versions count in
	// TECHO5's releases.
	"internal/feature/addons/sources.go":         {"TECHO5": "the original source's name"},
	"internal/feature/addons/feature.go":         {"TECHO5's add-on catalog": "about that catalog"},
	"internal/feature/addons/catalog/catalog.go": {"needs TECHO5 ": "that catalog's versions", "is TECHO5's own": "that catalog's checks", "TECHO5 for %s": "that catalog's checks"},
	"internal/feature/addons/writes.go":          {"writes more to storage": "a log line"},

	// The page's add-on stand-in, in log lines.
	"internal/feature/display/addon_standin.go": {"weather page's add-on": "a log line"},
	// A skin's name, shown through brand.Own (feature/display skin_packs.go).
	"internal/feature/display/skinpacks/techo5basic.json": {"TECHO5 BASIC": "rewritten where shown"},
}

func TestThePanelDoesNotSayTECHO5(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-tags", "panel,reverbox",
		"-f", `{{.ImportPath}}|{{.Dir}}|{{join .GoFiles " "}} {{join .CgoFiles " "}}|{{join .EmbedFiles " "}}`, ".")
	cmd.Env = append(os.Environ(), "GOOS=android", "GOARCH=arm64", "CGO_ENABLED=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	used := map[string]bool{}
	packages := 0
	say := func(file, text string) {
		for piece := range kept[file] {
			if strings.Contains(text, piece) {
				used[file+"|"+piece] = true
				return
			}
		}
		t.Errorf("%s says TECHO5: %q", file, text)
	}
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 4 {
			continue
		}
		_, p, ok := strings.Cut(f[0], "github.com/HuskerMinion/techo5/echod/")
		if !ok || p == "internal/lib/brand" || p == "internal/lib/locale" {
			continue
		}
		packages++
		for _, name := range strings.Fields(f[2]) {
			for _, text := range literals(t, filepath.Join(f[1], name)) {
				say(p+"/"+name, text)
			}
		}
		for _, name := range strings.Fields(f[3]) {
			b, err := os.ReadFile(filepath.Join(f[1], name))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.ContainsRune(string(b), 0) {
				for l := range strings.Lines(string(b)) {
					if strings.Contains(l, "TECHO5") {
						say(p+"/"+name, strings.TrimSpace(l))
					}
				}
			}
		}
	}
	if packages < 100 {
		t.Fatalf("only %d packages: the list is not of the program", packages)
	}
	for file, pieces := range kept {
		for piece := range pieces {
			if !used[file+"|"+piece] {
				t.Errorf("%s no longer says %q: take it off the list", file, piece)
			}
		}
	}
}

// literals are the string literals of a Go file that name TECHO5 and are not given to lib/brand.
func literals(t *testing.T, path string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec, *ast.Field:
			return false
		case *ast.CallExpr:
			if s, ok := n.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := s.X.(*ast.Ident); ok && pkg.Name == "brand" {
					return false
				}
			}
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			if v, err := strconv.Unquote(n.Value); err == nil && strings.Contains(v, "TECHO5") {
				out = append(out, v)
			}
		}
		return true
	})
	return out
}

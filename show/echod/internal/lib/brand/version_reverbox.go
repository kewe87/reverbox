//go:build reverbox

package brand

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

var (
	// ownVersion is a version of this edition's numbering (v2026.12.4, v2026.12.5-test1) or one of
	// TECHO5's, told apart by the year.
	ownVersion = regexp.MustCompile(`^v?((\d+)\.\d+\.\d+)(?:-test(\d+))?(?:_.*)?$`)
	// interimVersion is a build of this edition from before it had numbers of its own: 999.0.0, so that
	// TECHO5's releases never looked newer, with the TECHO5 release it was built from at the end.
	interimVersion = regexp.MustCompile(`^v?999\.0\.0_.*-(\d+\.\d+\.\d+)$`)
)

// BasedOn is format ("Based on %s") filled with the TECHO5 release the build is made from, or "" when
// the build was not told.
func BasedOn(format string) string {
	if layout.TECHO5Base == "" {
		return ""
	}
	return fmt.Sprintf(format, upstream+" "+strings.TrimPrefix(layout.TECHO5Base, "v"))
}

// Version is v as a person reads it. v itself stays what Home Assistant and the updater rank.
func Version(v string) string {
	if m := interimVersion.FindStringSubmatch(v); m != nil {
		return Name + " (" + upstream + " " + m[1] + ")"
	}
	m := ownVersion.FindStringSubmatch(v)
	if m == nil {
		return v
	}
	if year, _ := strconv.Atoi(m[2]); year < 2000 && !appNumbered {
		// TECHO5's own, in a slot from before this edition; v0.0.0-dev and the like never get here.
		return upstream + " " + m[1]
	}
	if m[3] != "" {
		return Name + " " + m[1] + " (Test " + m[3] + ")"
	}
	return Name + " " + m[1]
}

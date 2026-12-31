package crashreport

import (
	"regexp"

	"github.com/HuskerMinion/techo5/echod/internal/lib/redact"
)

// spoken are the log attributes that hold what somebody said, was told, asked for or is called. A
// crash report never carries them, whatever Send voice text says about the log itself.
var spoken = regexp.MustCompile(`(\b(?:text|said|heard|transcript|reply|answer|prompt|args|query|words|message|title|artist|album|station|caller|contact|from|name|ssid)=)("(?:[^"\\\n]|\\.)*"|[^\s"<]\S*)`)

// Scrub takes the private parts out of text: what was said first, then everything r knows and every
// shape lib/redact does. A nil r is one that knows no values of its own.
func Scrub(r *redact.Redactor, text string) string {
	if r == nil {
		r = redact.New()
	}
	return r.Text(spoken.ReplaceAllString(text, "${1}<removed>"))
}

package setup

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// A device without a screen chooses the commands' language on the setup page; one with a screen does
// that on the screen, and the page leaves it alone.
func TestTheCommandsLanguageWithoutAScreen(t *testing.T) {
	in(t)
	if got := offlineLanguageField(); (got == "") != hasScreen || !hasScreen && !strings.Contains(got, ">Deutsch<") {
		t.Fatalf("has a screen %v, field %q", hasScreen, got)
	}
	for _, tc := range []struct{ send, want string }{
		{"en", ""}, // what an unset language shows: left unset
		{"xx", ""},
		{"de", "de"},
		{"", "de"}, // a page open since before an update sends none
		{"en", "en"},
	} {
		v := url.Values{"followup": {"0"}, "followups": {"0"}}
		if tc.send != "" {
			v.Set("offlinelang", tc.send)
		}
		r := httptest.NewRequest("POST", "/setup/save", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if p := saveListening(r); p != "" {
			t.Fatalf("sent %q: %s", tc.send, p)
		}
		want := tc.want
		if hasScreen {
			want = ""
		}
		if got := config.Get().Screen.Language; got != want {
			t.Errorf("sent %q: language %q, want %q", tc.send, got, want)
		}
	}
}

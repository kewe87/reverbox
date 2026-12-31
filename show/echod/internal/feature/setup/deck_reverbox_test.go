//go:build reverbox

package setup

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
)

// deckPost is deck_show_test.go's, which is not built here; other forms' tests post with it.
func deckPost(form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/setup/save", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

//go:build reverbox

package setup

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// postTo is share_test.go's, which is not built here.
func postTo(f *Feature, path string, c *http.Cookie, v url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	f.serve(w, r)
	return w
}

// The forms of settings sharing are not taken: a page saved by a build with it gets nowhere.
func TestNoSharingRoutes(t *testing.T) {
	for _, p := range []string{"/setup/share", "/setup/share-copy", "/setup/share-request"} {
		if _, ok := routes[p]; ok {
			t.Errorf("%s is served", p)
		}
	}
}

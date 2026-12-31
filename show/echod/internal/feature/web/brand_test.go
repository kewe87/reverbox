package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/brand"
)

// The index of the web port is titled with the product's name.
func TestIndexNamesTheProduct(t *testing.T) {
	on := func() bool { return true }
	h := func(http.ResponseWriter, *http.Request) {}
	f := &Feature{pages: []page{{path: "/a", label: "A", open: on, h: h}, {path: "/b", label: "B", open: on, h: h}}}
	w := httptest.NewRecorder()
	f.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	body := w.Body.String()
	if want := "<title>" + brand.Name + "</title>"; !strings.Contains(body, want) || !strings.Contains(body, "<h1>"+brand.Name+"</h1>") {
		t.Errorf("index: %q", body)
	}
}

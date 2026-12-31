//go:build !reverbox

package addons

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// Without the reverbox tag the original's catalog is the only source: a list of others left on the
// storage is not read, and none is added or switched.
func TestOnlyTheOriginalsSourceWithoutTheTag(t *testing.T) {
	r := newRig(t)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	s := Source{ID: sourceID("github.com/owner/ours"), Name: "Ours", Address: "github.com/owner/ours", Key: key}
	if err := r.m.setSources([]*source{r.m.newSource(s)}, []string{OriginalSource}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.m.root, ".sources", "sources.json")); err != nil {
		t.Fatal(err)
	}
	m := newManager(r.m.root, r.clock, r.tables.run)
	m.device, m.download = r.m.device, r.m.download
	m.load()
	if st := m.Sources(); len(st) != 1 || st[0].ID != OriginalSource || st[0].Off {
		t.Errorf("the sources: %+v", st)
	}
	if _, err := m.LookSource(context.Background(), s.Address); err == nil {
		t.Error("a source was looked at")
	}
	if m.TrustSource(context.Background(), Asked{Source: s}) == nil {
		t.Error("a source was added")
	}
	if m.SwitchSource(OriginalSource, false) == nil {
		t.Error("the original's was switched off")
	}
}

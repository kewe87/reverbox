package config

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/layout"
)

// A screen-language listener may read the config, even while it is told the language the device's
// first load found: that telling is not inside the load's once, which the read would wait on.
func TestALanguageListenerMayReadTheConfigOnTheFirstLoad(t *testing.T) {
	oldPath, oldShared := layout.StatePath, shared.Load()
	screenLangMu.Lock()
	oldFns := slices.Clone(screenLangFn)
	screenLangMu.Unlock()
	t.Cleanup(func() {
		layout.StatePath = oldPath
		shared.Store(oldShared)
		once = sync.Once{}
		once.Do(func() {})
		screenLangMu.Lock()
		screenLangFn = oldFns
		screenLangMu.Unlock()
	})

	layout.StatePath = filepath.Join(t.TempDir(), "state.json")
	shared.Store(nil)
	once = sync.Once{}
	var told []string
	OnScreenLanguage(func(lang string) {
		_ = Get() // waited on the load's once, which never finished
		told = append(told, lang)
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Get()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the first load waited on a listener that reads the config")
	}
	if len(told) != 1 {
		t.Fatalf("listener told %q, want the loaded language once", told)
	}
}

// Until 12 or 24 hours are chosen the clock follows the language; a choice stays.
func TestClockFollowsLanguageUntilChosen(t *testing.T) {
	Use(filepath.Join(t.TempDir(), "state.json"))
	for i, s := range []struct {
		do      func() error
		clock24 bool
	}{
		{func() error { return Set().Screen().Language("de") }, true},
		{func() error { return Set().Screen().Language("en") }, false},
		{func() error { return Set().Screen().Language("ja") }, true},
		{func() error { return Set().Screen().ClockFormat(false, false) }, false},
		{func() error { return Set().Screen().Language("de") }, false},
		{func() error { return Set().Screen().Clock24(true) }, true},
		{func() error { return Set().Screen().Language("en") }, true},
	} {
		if err := s.do(); err != nil {
			t.Fatal(err)
		}
		if got := Get().Screen.Clock24; got != s.clock24 {
			t.Errorf("step %d: 24 hours %v, want %v", i, got, s.clock24)
		}
	}
}

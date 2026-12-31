package safe

import (
	"strings"
	"testing"
	"time"
)

// A panic a goroutine is saved from is told to whoever keeps the crash reports.
func TestARecoveredPanicIsTold(t *testing.T) {
	got := make(chan Panic, 1)
	defer Recovered.Listen(func(p Panic) { got <- p })()
	Go("a test", func() { panic("boom") })
	select {
	case p := <-got:
		if p.In != "a test" || p.Value != "boom" || !strings.Contains(string(p.Stack), "safe_test.go") {
			t.Errorf("%q %q %s", p.In, p.Value, p.Stack)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not told")
	}
}

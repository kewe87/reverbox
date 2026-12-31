// Package safe starts goroutines that cannot take the process down with them.
package safe

import (
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hook"
)

// Panic is a panic a goroutine was saved from.
type Panic struct {
	In, Value string
	Stack     []byte
}

// Recovered is told of every one (feature/crashreport). Listeners run on the goroutine that panicked
// and must not block.
var Recovered hook.Hook[Panic]

// Go runs f on its own goroutine, turning a panic into a log line rather than a dead process.
//
// Every goroutine needs its own recover — a panic in one cannot be caught anywhere else — and init
// discards echod's stderr, so an uncaught one looks like a silent restart. Starting the goroutine
// here rather than leaving it to the caller is what makes that impossible to forget.
func Go(what string, f func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				slog.Error("recovered from a panic",
					"in", what, "panic", r, "stack", string(stack))
				Recovered.Emit(Panic{In: what, Value: fmt.Sprint(r), Stack: stack})
			}
		}()
		f()
	}()
}

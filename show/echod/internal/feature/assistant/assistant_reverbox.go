//go:build reverbox

// Package assistant is not in the Reverbox edition: the device answers no turn without Home Assistant,
// so there is no chat model, no web search and no tools for one. What a build with it saved is left as
// it is (config.DirectBuilt).
package assistant

// SetScreen takes the pages the screen offers the assistant, and there is no assistant to use them.
func SetScreen(func(page string) bool) {}

//go:build reverbox

package main

import (
	"os"
	"strings"
	"testing"
)

func TestRescueKeyIsReverboxs(t *testing.T) {
	src, err := os.ReadFile("../../internal/update/edition_reverbox.go")
	if err != nil {
		t.Fatal(err)
	}
	if rescueKey == releaseKey || !strings.Contains(string(src), `"`+rescueKey+`"`) {
		t.Errorf("the rescue package's key %s is not the one Reverbox's releases are signed with", rescueKey)
	}
}

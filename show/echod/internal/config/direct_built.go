//go:build !reverbox

package config

// DirectBuilt is whether this build answers turns without Home Assistant: the direct pipeline (Brain)
// and realtime voice (Realtime). A variable, for the tests of what is built either way.
var DirectBuilt = true

//go:build reverbox

package config

// DirectBuilt is whether this build answers turns without Home Assistant. The Reverbox edition does
// not: a saved choice of the direct pipeline, or of a wake word for realtime voice, is kept, and Home
// Assistant answers. A variable, for the tests that use the direct pipeline as their rig.
var DirectBuilt = false

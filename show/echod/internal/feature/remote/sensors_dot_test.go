//go:build dot && !reverbox

package remote_test

// roomSensors is how many of the room's sensors a build registers: a Dot has no camera, so it has the
// presence sensor and no sleep sensor.
const roomSensors = 1

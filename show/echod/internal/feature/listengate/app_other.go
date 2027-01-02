//go:build !dot && !panel && !reverbox

package listengate

// Only a panel has an app between the daemon and its display and microphone.
func displayOn() bool { return true }

func tellApp(bool) {}

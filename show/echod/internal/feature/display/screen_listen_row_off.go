//go:build !dot && reverbox && !panel

package display

// The Reverbox edition's Echo Show does not offer listening only while the screen is on.
func screenListenRows() []settingRow { return nil }

func screenListenTap() {}

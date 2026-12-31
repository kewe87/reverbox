//go:build !linux

package crashreport

// Memory is nothing where the device's kernel is not there to ask.
func Memory(string) string { return "" }

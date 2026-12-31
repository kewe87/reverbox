//go:build !reverbox || dot || spot || panel

package crashreport

// The kernel's own settings stay as they are.
const rebootOnOops = false

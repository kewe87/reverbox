//go:build !reverbox

package addons

// holdRemedy has no advice to give: what a kernel without the owner match needs differs by device.
func holdRemedy(string) string { return "" }

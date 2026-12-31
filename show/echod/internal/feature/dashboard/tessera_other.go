//go:build !dot && (spot || reverbox)

package dashboard

// hasTessera is false on the Spot, whose round screen Tessera has no layout for.
const hasTessera = false

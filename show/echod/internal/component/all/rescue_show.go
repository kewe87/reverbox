//go:build reverbox && !dot && !spot && !panel

package all

// The Echo Show's way into its rescue system when Wi-Fi is lost. Reverbox's alone, and apart from
// all_reverbox.go, which follows all.go.
import _ "github.com/HuskerMinion/techo5/echod/internal/feature/rescuewatch"

package component

import "github.com/HuskerMinion/techo5/echod/internal/lib/hook"

// What a profile build (the reverbox tag, profile_reverbox.go) tells the rest of the daemon. A build
// without the tag keeps everything, and none of these changes anything there (profile_off.go).

// HomeViewsOffered is whether an add-on that draws its own home screen is there to be chosen. The
// screen sets it; its choice is a Clock style, which a profile therefore keeps in sight while there is one.
var HomeViewsOffered func() bool

// ProfileChanged fires when the settings in sight change (ShowAll).
var ProfileChanged hook.Hook[struct{}]

package catalog

import "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

// The level of ha.signin is added from here, so the list itself is left as it is.
func init() {
	Features = append(Features, addonapi.LevelHASignIn1)
}

//go:build !reverbox

package component

import (
	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Without a profile every setting and every part is kept (profile.go).

// Profile is ents as the profile lists them.
func Profile(ents []esphome.Entity, _ config.Config) []esphome.Entity { return ents }

// ProfileHides is whether the profile keeps the group out of sight now.
func ProfileHides(string) bool { return false }

// Shipped is whether this build carries the component or the entity of that name.
func Shipped(string) bool { return true }

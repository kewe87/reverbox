// Package rescuewatch takes a Dot that has had no Wi-Fi for a quarter of an hour into its rescue system,
// where a phone can give it another network or new firmware (internal/rescue). Only the Dots' builds carry
// it, and it does nothing on a device without a rescue system that comes back by itself once it finds a
// network (techo5-rescue-now --check-nowifi), so that a router that was off for a while strands nobody.
package rescuewatch

//go:build !dot

package display

import (
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
)

// unrung is a call waiting to be answered while the Sleep sensor has the device asleep: it waits on its
// page without sounding (phone's ring), and it lights nothing either.
func unrung(st phone.State) bool { return st.Phase == phone.Ringing && config.Asleep() }

// callToSee is whether there is a call the screen is lit or brightened for.
func callToSee() bool { return phone.Get().Busy() && !unrung(phone.Get().State()) }

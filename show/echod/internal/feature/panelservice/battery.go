//go:build panel

package panelservice

import (
	"strconv"

	esphome "github.com/ygelfand/go-esphome-device"
)

// The tablet's battery, which only its app can read: "battery <percent> <0|1 charging>" at every
// connection and when either changes. A tablet with no battery says nothing, and has no sensors.

type battery struct {
	level    *esphome.Sensor
	charging *esphome.BinarySensor
	said     bool // the app has reported one
	percent  int
	filling  bool
}

func newBattery() battery {
	return battery{
		level: &esphome.Sensor{
			Base: esphome.Base{ObjectID: "battery_level", Name: "Battery", Category: esphome.CategoryDiagnostic},
			Unit: "%", DeviceClass: "battery", StateClass: esphome.StateClassMeasurement,
		},
		charging: &esphome.BinarySensor{
			Base:        esphome.Base{ObjectID: "battery_charging", Name: "Charging", Category: esphome.CategoryDiagnostic},
			DeviceClass: "battery_charging",
		},
	}
}

func (s *Service) appSaysBattery(args []string) {
	if len(args) != 2 || (args[1] != "0" && args[1] != "1") {
		return
	}
	percent, err := strconv.Atoi(args[0])
	if err != nil || percent < 0 || percent > 100 {
		return
	}
	s.mu.Lock()
	first := !s.battery.said
	s.battery.said, s.battery.percent, s.battery.filling = true, percent, args[1] == "1"
	s.mu.Unlock()
	s.battery.level.Set(float32(percent))
	s.battery.charging.Set(args[1] == "1")
	if first {
		s.relist()
	}
}

// Battery is the tablet's charge in percent and whether it is charging; false with none reported.
func (s *Service) Battery() (percent int, charging, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.battery.percent, s.battery.filling, s.battery.said
}

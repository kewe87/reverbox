package config

import "testing"

// Which entity speaks for this device's room and its sleepers, and what they said, are the device's own:
// a settings file neither wakes a sleeping camera nor puts one to sleep. The Home sensor is the
// household's and travels.
func TestARestoreKeepsTheSleepLock(t *testing.T) {
	here, file := Defaults(), Defaults()
	here.Presence = Presence{Sensor: "binary_sensor.here", SleepSensor: "binary_sensor.sleep", Asleep: true}
	file.Presence = Presence{Sensor: "binary_sensor.there", HomeSensor: "zone.home", Away: true}
	KeepOwn(&file, here)
	p := file.Presence
	if p.Sensor != "binary_sensor.here" || p.SleepSensor != "binary_sensor.sleep" || !p.Asleep || !p.Sleeping() {
		t.Errorf("after a restore: %+v", p)
	}
	if p.HomeSensor != "zone.home" || p.Away {
		t.Errorf("the Home sensor travels, what it said does not: %+v", p)
	}
}

package addons

import (
	"strings"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// What Home Assistant is told of the access history: how often add-ons were refused something in the
// last seven days, and the latest refusal in words, as the crash reports are told.

// stateMost is what of a text sensor's state is sent: Home Assistant keeps 255 characters.
const stateMost = 250

type accessSensors struct {
	refused *esphome.Sensor
	latest  *esphome.TextSensor
}

func newAccessSensors() accessSensors {
	return accessSensors{
		refused: &esphome.Sensor{
			Base: esphome.Base{ObjectID: "denied_access_7d", Icon: "mdi:shield-alert-outline",
				Category: esphome.CategoryDiagnostic},
			StateClass: esphome.StateClassMeasurement,
		},
		latest: &esphome.TextSensor{
			Base: esphome.Base{ObjectID: "denied_access_last", Icon: "mdi:shield-off-outline",
				Category: esphome.CategoryDiagnostic},
		},
	}
}

func (f *Feature) language() string {
	if l := f.lang.Load(); l != nil {
		return *l
	}
	return ""
}

// Restore names the sensors in the device's language.
func (f *Feature) Restore(c config.Config) {
	f.lang.Store(&c.Screen.Language)
	f.name()
}

// name gives the sensors their names; only while nothing is connected, or before.
func (f *Feature) name() {
	f.sensors.refused.Name = locale.Text(f.language(), "addon_denied_count")
	f.sensors.latest.Name = locale.Text(f.language(), "addon_denied_last")
}

// followLanguage keeps the names in the device's language.
func (f *Feature) followLanguage() {
	config.OnScreenLanguage(func(lang string) { f.lang.Store(&lang) })
	component.Between.Listen(func(struct{}) { f.name() })
	f.name()
}

// publishAccess sets the sensors from the history.
func (f *Feature) publishAccess() {
	if f.sensors.refused == nil {
		return
	}
	n, id, latest := f.Refused()
	f.sensors.refused.Set(float32(n))
	lang := f.language()
	if id == "" {
		f.sensors.latest.Set(locale.Text(lang, "addon_denied_none"))
		return
	}
	name := id
	for _, s := range f.Installed() {
		if s.ID == id {
			name = s.Name
			break
		}
	}
	f.sensors.latest.Set(describeRefusal(lang, name, latest))
}

// describeRefusal is a refusal in a line: the add-on, what it wanted, where to and how often.
func describeRefusal(lang, name string, a Access) string {
	var b strings.Builder
	b.WriteString(name + ": " + RightWords(lang, a.Right))
	switch {
	case a.Target != "":
		b.WriteString(" (" + a.Target + ")")
	case a.Others:
		b.WriteString(" (" + locale.Text(lang, "web_addons_history_more") + ")")
	}
	b.WriteString(", " + TimesWords(lang, a.Count))
	s := b.String()
	if r := []rune(s); len(r) > stateMost {
		s = string(r[:stateMost]) + "…"
	}
	return s
}

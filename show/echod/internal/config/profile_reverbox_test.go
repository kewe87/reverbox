//go:build reverbox

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A new device of the edition starts with its defaults, and so does one reset for someone else.
func TestANewDeviceStartsWithTheProfile(t *testing.T) {
	check := func(when string, c Config) {
		t.Helper()
		if c.Home.Weather != WeatherOff || c.Screen.HomeView != HomeViewBrowser {
			t.Errorf("%s: weather %q, home view %q, want off and browser", when, c.Home.Weather, c.Screen.HomeView)
		}
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := loadDevice(path)
	if err != nil {
		t.Fatal(err)
	}
	check("new", st.Get())

	if err := os.WriteFile(path, []byte(`{"home":{"weather":"weather.kept"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err = loadDevice(path); err != nil {
		t.Fatal(err)
	}
	if c := st.Get(); c.Home.Weather != "weather.kept" || c.Screen.HomeView != "" {
		t.Errorf("a device set up: weather %q, home view %q, want its own", c.Home.Weather, c.Screen.HomeView)
	}
	if err := st.Set().FirstRun().ForSomeoneElse(); err != nil {
		t.Fatal(err)
	}
	check("reset", st.Get())
}

//go:build panel

package panelservice

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"unicode"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/lib/panelctl"
)

// What the app can be asked for, and says it can: "service can settings restart reload reboot" from
// the app, "service restart" to it.
const (
	Settings = "settings"
	Reload   = "reload"
	Restart  = "restart"
	Reboot   = "reboot"
	// Open shows a page of the start page's server: "service open <path or address>". The app says
	// whether it may be shown.
	Open = "open"
)

// openMax is the longest a path or address may be, as long as a Home Assistant text can be.
const openMax = 255

func init() {
	component.Register(component.Device, Get(), component.Order(85))
	panelctl.Handle("service", func(args []string) { Get().appSays(args) })
	panelctl.Handle("kiosk", func(args []string) { Get().appSaysKiosk(args) })
	panelctl.Handle("battery", func(args []string) { Get().appSaysBattery(args) })
}

// Service is what the app last said it can do.
type Service struct {
	buttons map[string]*esphome.Button
	kiosk   *esphome.Switch // the app's kiosk mode, so there is a way out of it from Home Assistant
	page    *esphome.Text   // a page to show, for an automation: a value set is a command, never kept

	// tell asks the app, and relist has Home Assistant read the entities again. Fields, for tests.
	tell   func(line string)
	relist func()

	mu     sync.Mutex
	can    []string
	kiosks bool // the app has said how its kiosk mode is

	battery battery // battery.go
}

var (
	once   sync.Once
	shared *Service
)

// Get returns the service actions.
func Get() *Service {
	once.Do(func() {
		shared = build(panelctl.Tell, func() {
			component.Relist.Emit(struct{}{})
			component.Reconnect.Emit(struct{}{})
		})
	})
	return shared
}

func build(tell func(string), relist func()) *Service {
	s := &Service{tell: tell, relist: relist, battery: newBattery()}
	button := func(word, id, name, icon, class string) *esphome.Button {
		return &esphome.Button{
			Base:        esphome.Base{ObjectID: id, Name: name, Icon: icon, Category: esphome.CategoryConfig},
			DeviceClass: class,
			OnPress:     func() { s.Do(word) },
		}
	}
	s.buttons = map[string]*esphome.Button{
		Reload:  button(Reload, "reload_start_page", "Reload start page", "mdi:web-refresh", ""),
		Restart: button(Restart, "restart_app", "Restart app", "mdi:restart", ""),
		Reboot:  button(Reboot, "restart_tablet", "Restart tablet", "mdi:tablet", "restart"),
	}
	s.kiosk = &esphome.Switch{
		Base: esphome.Base{ObjectID: "kiosk_mode", Name: "Kiosk mode", Icon: "mdi:tablet-dashboard",
			Category: esphome.CategoryConfig},
		// The switch moves when the app says it did.
		OnCommand: func(on bool) {
			if on {
				s.tell("kiosk on")
			} else {
				s.tell("kiosk off")
			}
		},
	}
	s.page = &esphome.Text{
		Base: esphome.Base{ObjectID: "open_page", Name: "Open page", Icon: "mdi:open-in-app",
			Category: esphome.CategoryConfig},
		MaxLength: openMax,
		OnCommand: func(v string) { s.OpenPage(v) },
	}
	s.page.Set("")
	return s
}

// OpenPage asks the app to show a path or address. What couldn't be one word on the control line is
// refused here; what isn't on the start page's server, by the app.
func (s *Service) OpenPage(v string) {
	switch {
	case v == "" || !s.Can(Open):
		return
	case len(v) > openMax || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		slog.Warn("panel service: not a path or an address; refused", "length", len(v))
		return
	}
	slog.Info("panel service asked for", "action", Open)
	s.tell("service " + Open + " " + v)
}

func (s *Service) Name() string { return "panel service" }

// Entities is a button for each thing the app says it can do, and the kiosk switch. Its settings are
// for who is at the tablet, so they have none.
func (s *Service) Entities() []esphome.Entity {
	var ents []esphome.Entity
	s.mu.Lock()
	if s.kiosks {
		ents = append(ents, s.kiosk)
	}
	if s.battery.said {
		ents = append(ents, s.battery.level, s.battery.charging)
	}
	s.mu.Unlock()
	if s.Can(Open) {
		ents = append(ents, s.page)
	}
	for _, word := range []string{Reload, Restart, Reboot} {
		if s.Can(word) {
			ents = append(ents, s.buttons[word])
		}
	}
	return ents
}

// Can is whether the app said it can do this.
func (s *Service) Can(word string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.can, word)
}

// Do asks the app for one of them.
func (s *Service) Do(word string) {
	if !s.Can(word) {
		return
	}
	slog.Warn("panel service asked for", "action", word)
	s.tell("service " + word)
}

func (s *Service) appSaysKiosk(args []string) {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return
	}
	s.mu.Lock()
	first := !s.kiosks
	s.kiosks = true
	s.mu.Unlock()
	s.kiosk.Set(args[0] == "on")
	if first {
		s.relist()
	}
}

func (s *Service) appSays(args []string) {
	if len(args) < 1 || args[0] != "can" {
		return
	}
	can := slices.Clone(args[1:])
	slices.Sort(can)
	s.mu.Lock()
	changed := !slices.Equal(s.can, can)
	s.can = can
	s.mu.Unlock()
	if changed {
		s.relist()
	}
}

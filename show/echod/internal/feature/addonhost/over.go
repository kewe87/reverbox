package addonhost

import (
	"github.com/HuskerMinion/techo5/echod/internal/feature/addons"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

// Over is a Host in front of srv alone, with no add-on installed. The display's tests run its frames
// against this: a method the screen asks for and the host lacks then shows there, not on a device.
func Over(srv *serve.Server) *Host {
	return &Host{srv: srv, entities: map[string]*addonEntities{}, tracks: map[string]*track{},
		grants: func() []addons.APIGrant { return nil }, names: func() map[string]string { return nil },
		icons: func() map[string]string { return nil }, noDrawer: func() map[string]bool { return nil }}
}

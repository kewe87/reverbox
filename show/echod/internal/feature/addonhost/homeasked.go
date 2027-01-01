package addonhost

import (
	"context"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hook"
)

// HomeViewAsked fires with an add-on's id when a person asks it, from Home Assistant, to come up: the
// display brings it to the screen where it is the home view.
var HomeViewAsked hook.Hook[string]

func asksForView(id, command string) {
	if command == "start" || command == "open" {
		HomeViewAsked.Emit(id)
	}
}

// PressCommand is an add-on's command button pressed in Home Assistant: the command is sent and not
// waited for.
func (h *Host) PressCommand(id, cmd string) {
	if _, err := h.srv.Command(context.Background(), id, cmd, nil, "button", false); err != nil {
		logCommand(id, cmd, err)
		return
	}
	asksForView(id, cmd)
}

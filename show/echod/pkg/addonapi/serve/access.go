package serve

import (
	"errors"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Telling the device which rights an add-on used, and which it was refused, for the access history it
// shows the owner. Only the right is told: never an argument, an entity, a word or any sound.

// AccessKind is how a right came into use.
type AccessKind int

const (
	// AccessUsed is one use of a right.
	AccessUsed AccessKind = iota
	// AccessDenied is a request refused because the add-on has not the right to it.
	AccessDenied
	// AccessOngoing is a use that goes on: room audio flowing, states being told.
	AccessOngoing
)

// micTold is how many 20 ms frames of room audio go by between two words that it still flows: a minute.
const micTold = 3000

func (s *Server) access(id, right string, kind AccessKind) {
	if s.Access != nil && right != "" {
		s.Access(id, right, kind)
	}
}

// opAccess notes how one request ended: the right it needs as used, or as refused.
func (s *Server) opAccess(c *conn, req addonapi.Request, err error) {
	if s.Access == nil {
		return
	}
	right, ok := needs[req.Op]
	if !ok {
		return
	}
	denied := err != nil && addonapi.CodeOf(err) == addonapi.CodeDenied
	if errors.As(err, new(netRefusal)) {
		return // noted already, under the network right it lacks (reach.go)
	}
	if err != nil && !denied {
		return
	}
	// Asking how it stands, or giving something up, is no use of the right.
	switch req.Op {
	case addonapi.OpMicStatus, addonapi.OpMicStop, addonapi.OpWakeStatus, addonapi.OpWakeUnregister, addonapi.OpTalkReady:
		if !denied {
			return
		}
	}
	g := c.a.grant
	// The requests that need a second right beside the one of the request.
	switch req.Op {
	case addonapi.OpCommandReply:
		var r addonapi.CommandReply
		if args(req, &r) == nil && r.ListenSeconds != 0 && g.Has(right) {
			right = addonapi.CapListenLonger
		}
	case addonapi.OpWakeRegister, addonapi.OpWakeReport, addonapi.OpWakeStatus, addonapi.OpWakeUnregister:
		if denied && g.Has(right) && !g.Has(addonapi.CapMicListen) {
			right = addonapi.CapMicListen
		}
	case addonapi.OpSoundPlay:
		if denied && g.Has(right) && !g.Has(addonapi.CapSoundUpload) {
			right = addonapi.CapSoundUpload
		}
	}
	kind := AccessUsed
	if denied {
		kind = AccessDenied
	}
	s.access(g.ID, right, kind)
}

package serve

import (
	"math"
	"time"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// The levels of a voice turn (addonapi/voicelevel.go): while the device listens or replies and a
// connection has asked, one goroutine reads the device's level and sends it on. A connection that is
// behind with what it has been sent misses readings rather than being dropped for them.

// VoiceLeveler is a Device that can say how loud a voice turn is.
type VoiceLeveler interface {
	// VoiceLevel is, from 0 to 1, the talker's level for addonapi.VoiceListening and the reply's for
	// addonapi.VoiceReplying.
	VoiceLevel(state string) float64
}

func init() { needs[addonapi.OpVoiceLevels] = addonapi.CapVoiceEvents }

func levelled(state string) bool {
	return state == addonapi.VoiceListening || state == addonapi.VoiceReplying
}

// voiceLevels is voice.levels on the connection c.
func (s *Server) voiceLevels(c *conn, req addonapi.Request) (any, error) {
	var v addonapi.VoiceLevels
	if err := args(req, &v); err != nil {
		return nil, err
	}
	c.levels.Store(v.On)
	s.levelStart()
	return nil, nil
}

// levelConns is the connections that asked for levels.
func (s *Server) levelConns() []*conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*conn
	for _, a := range s.addons {
		for c := range a.conns {
			if c.levels.Load() && c.greeted() {
				out = append(out, c)
			}
		}
	}
	return out
}

// levelStart starts the readings where there is a turn to read and somebody to tell.
func (s *Server) levelStart() {
	d, ok := s.Device.(VoiceLeveler)
	if !ok || len(s.levelConns()) == 0 {
		return
	}
	f := &s.voice
	f.mu.Lock()
	start := !f.levels && levelled(f.now)
	f.levels = f.levels || start
	f.mu.Unlock()
	if start {
		go s.levelRun(d)
	}
}

func (s *Server) levelRun(d VoiceLeveler) {
	f := &s.voice
	tick := time.NewTicker(addonapi.VoiceLevelEvery)
	defer tick.Stop()
	for range tick.C {
		f.mu.Lock()
		state := f.now
		f.levels = levelled(state)
		f.mu.Unlock()
		if !levelled(state) {
			return
		}
		conns := s.levelConns()
		if len(conns) == 0 {
			continue
		}
		level := math.Round(100*min(max(d.VoiceLevel(state), 0), 1)) / 100
		ev := addonapi.Event{Event: addonapi.EventVoiceLevel, Data: mustJSON(addonapi.VoiceLevel{State: state, Level: level})}
		for _, c := range conns {
			if len(c.out) < outQueue/4 {
				c.send(ev)
			}
		}
	}
}

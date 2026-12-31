package api

import (
	"context"
	"hash/fnv"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"
	"google.golang.org/protobuf/proto"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// listedActions is every action Home Assistant is offered (a variable for the tests).
var listedActions = func() []*esphome.Action { return heardActions(component.Default().Actions()) }

// inOrder is ents with each action finished before the connection's next message is read. The library
// runs an action on a goroutine of its own, so two sent close together could finish in either order: a
// timer started and canceled, a video played and stopped, an action and the switch or volume set after
// it. A connection's messages take effect in the order Home Assistant sent them; other connections are
// not held up.
func inOrder(ents *esphome.Entities, actions []*esphome.Action) esphome.Handler {
	byKey := make(map[uint32]*esphome.Action, len(actions))
	for _, a := range actions {
		byKey[actionKey(a.Name)] = a
	}
	return &ordered{Entities: ents, actions: byKey}
}

// ordered embeds the entities, so the server still finds in it what it binds them by to send states.
type ordered struct {
	*esphome.Entities
	actions map[uint32]*esphome.Action
}

func (o *ordered) Handle(ctx context.Context, c *esphome.Conn, msg proto.Message) error {
	m, ok := msg.(*api.ExecuteServiceRequest)
	if !ok {
		return o.Entities.Handle(ctx, c, msg)
	}
	a, ok := o.actions[m.GetKey()]
	if !ok {
		return o.Entities.Handle(ctx, c, msg)
	}
	// The library still decodes the arguments and answers: it is handed this one action, with a Run
	// that says when it is done.
	done := make(chan struct{})
	one := *a
	one.Run = func(call esphome.Call) (any, error) {
		defer close(done)
		return a.Run(call)
	}
	only := esphome.NewEntities()
	if err := only.AddActions(&one); err != nil {
		return err
	}
	if err := only.Handle(ctx, c, msg); err != nil {
		return err
	}
	<-done
	return nil
}

// actionKey is the key the library lists an action under (FNV-1 of "action:" and its name).
func actionKey(name string) uint32 {
	h := fnv.New32()
	_, _ = h.Write([]byte("action:" + name))
	return h.Sum32()
}

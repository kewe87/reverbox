package api

import (
	"context"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// serveOrdered serves a switch and two actions that write what they saw to log: "slow" takes a while,
// "fast" none.
func serveOrdered(t *testing.T) (addr string, sw *esphome.Switch, log func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	note := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, s)
	}
	sw = &esphome.Switch{Base: esphome.Base{ObjectID: "mic_mute", Name: "Mic mute"}}
	sw.OnCommand = func(bool) { note("switch") }
	actions := []*esphome.Action{
		{Name: "slow", Args: []esphome.Arg{{Name: "word", Type: esphome.ArgString}}, Run: func(c esphome.Call) (any, error) {
			time.Sleep(200 * time.Millisecond)
			note("slow " + c.String("word"))
			return nil, nil
		}},
		{Name: "fast", Run: func(esphome.Call) (any, error) { note("fast"); return nil, nil }},
	}
	ents := esphome.NewEntities()
	if err := ents.Add(sw); err != nil {
		t.Fatal(err)
	}
	if err := ents.AddActions(actions...); err != nil {
		t.Fatal(err)
	}
	srv := &esphome.Server{Info: esphome.Info{Name: "test"}, Handler: esphome.Chain(inOrder(ents, actions))}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return ln.Addr().String(), sw, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

func execute(name string, call uint32, words ...string) *api.ExecuteServiceRequest {
	m := &api.ExecuteServiceRequest{Key: actionKey(name), CallId: call}
	for _, w := range words {
		m.Args = append(m.Args, &api.ExecuteServiceArgument{String_: w})
	}
	return m
}

// What a connection sends takes effect in the order it was sent: an action, then the next action and
// the command after it.
func TestAConnectionsActionsRunInOrder(t *testing.T) {
	addr, sw, log := serveOrdered(t)
	h := dialHA(t, addr)
	h.send(&api.HelloRequest{ClientInfo: "Home Assistant"})
	until[*api.HelloResponse](h)

	h.send(execute("slow", 1, "first"), execute("fast", 2), &api.SwitchCommandRequest{Key: sw.Key(), State: true})
	for _, want := range []uint32{1, 2} {
		if got := until[*api.ExecuteServiceResponse](h); got.GetCallId() != want || !got.GetSuccess() {
			t.Fatalf("answer %d, success %v; want %d", got.GetCallId(), got.GetSuccess(), want)
		}
	}
	h.send(&api.PingRequest{})
	until[*api.PingResponse](h)
	if got, want := log(), []string{"slow first", "fast", "switch"}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}

	// The states still go out: the server finds the entities behind the ordering.
	h.send(&api.SubscribeStatesRequest{})
	until[*api.SwitchStateResponse](h)
	sw.Set(true)
	if st := until[*api.SwitchStateResponse](h); !st.GetState() {
		t.Error("a change did not arrive")
	}
}

// Another connection is not held up by an action that is still running.
func TestAnotherConnectionIsNotHeldUp(t *testing.T) {
	addr, _, log := serveOrdered(t)
	one, two := dialHA(t, addr), dialHA(t, addr)
	for _, h := range []*haClient{one, two} {
		h.send(&api.HelloRequest{ClientInfo: "Home Assistant"})
		until[*api.HelloResponse](h)
	}
	one.send(execute("slow", 1, "one"))
	time.Sleep(20 * time.Millisecond)
	two.send(execute("fast", 2))
	until[*api.ExecuteServiceResponse](two)
	until[*api.ExecuteServiceResponse](one)
	if got, want := log(), []string{"fast", "slow one"}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// The device's own handler keeps the order, not only one a test puts together.
func TestTheServedHandlerKeepsActionsInOrder(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	var mu sync.Mutex
	var seen []string
	note := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, s)
	}
	saved := listedActions
	t.Cleanup(func() { listedActions = saved })
	listedActions = func() []*esphome.Action {
		return []*esphome.Action{
			{Name: "slow", Run: func(esphome.Call) (any, error) { time.Sleep(200 * time.Millisecond); note("slow"); return nil, nil }},
			{Name: "fast", Run: func(esphome.Call) (any, error) { note("fast"); return nil, nil }},
		}
	}
	a := &API{replies: newReplies()}
	if err := a.list(); err != nil {
		t.Fatal(err)
	}
	srv := a.serverFor(nil)
	srv.PSK = nil
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	h := dialHA(t, ln.Addr().String())
	h.send(&api.HelloRequest{ClientInfo: "Home Assistant"})
	until[*api.HelloResponse](h)
	h.send(execute("slow", 1), execute("fast", 2))
	until[*api.ExecuteServiceResponse](h)
	until[*api.ExecuteServiceResponse](h)
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"slow", "fast"}; !slices.Equal(seen, want) {
		t.Errorf("ran %q, want %q", seen, want)
	}
}

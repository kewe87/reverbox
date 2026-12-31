//go:build linux

package rescue

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The page on the device's own network, which is open. The approval is the same as on any other (gate.go); what
// this gives is that a session is good only the way it was made, and that the sessions of this network end
// with it.
//
// Which way a request came is told by the socket that took its connection, never by an address: a listener of
// its own, bound to the access point's interface, is there while that network is open. A device on another
// network can send to apAddress, or name an address of that network as its own, but its packets come in on
// another interface, and the kernel gives them to the other listener.
//
// Everything else is as on any network: a change needs an approved session, its token, and the page's own
// Origin and Host.

// netID is one time the device's own network is open, and 0 any other way to the page.
type netID int

type netKey struct{}

// netOf is the way a request came.
func netOf(r *http.Request) netID {
	id, _ := r.Context().Value(netKey{}).(netID)
	return id
}

// openOwn serves the page on the device's own network until end is called.
func (s *Server) openOwn(ctx context.Context) (end func(), err error) {
	l, err := listenPage(ctx, apAddress+":80", s.Guard.p.apInterface())
	if err != nil {
		return nil, err
	}
	return s.serveOwn(l), nil
}

// serveOwn serves the page on l, which takes connections from the device's own network and no others.
func (s *Server) serveOwn(l net.Listener) (end func()) {
	s.smu.Lock()
	s.nets++
	id := s.nets
	s.own = id
	s.smu.Unlock()
	srv := s.server(id)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("rescue: the page on the device's own network ended", "err", err)
		}
	}()
	return func() {
		s.smu.Lock()
		if s.own == id {
			s.own = 0
		}
		for k, v := range s.sessions {
			if v.net == id {
				delete(s.sessions, k)
			}
		}
		s.smu.Unlock()
		srv.Close()
		<-done
	}
}

// server is the page for requests that come in one way.
func (s *Server) server(id netID) *http.Server {
	return &http.Server{
		Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10, ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug),
		BaseContext: func(net.Listener) context.Context { return context.WithValue(context.Background(), netKey{}, id) },
	}
}

// listenPage listens at addr, on one interface only when there is a name of one. Two listeners can have the
// port at once, and the kernel gives a connection to the one that names its interface.
//
// IPv4 only: the Host a request has to name is the address it came in on, and that is the one the ring's owner
// is told.
func listenPage(ctx context.Context, addr, dev string) (net.Listener, error) {
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var err error
		if cerr := c.Control(func(fd uintptr) {
			err = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
			if dev == "" {
				err = nil // the page is up without it as well, and then the other listener is not
			} else if err == nil {
				err = unix.BindToDevice(int(fd), dev)
			}
		}); cerr != nil {
			return cerr
		}
		return err
	}}
	return lc.Listen(ctx, "tcp4", addr)
}

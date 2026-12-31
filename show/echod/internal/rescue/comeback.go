//go:build linux

package rescue

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

// returnsMark is the file in the store that says the rescue system whose image has this id comes back by itself
// from having no Wi-Fi. The firmware sends a device here by itself only when it is there.
const returnsMark = "rescue-returns-by-itself"

// markComesBack leaves that mark. Only once a network was joined: a rescue system that has not got that far has
// not shown that it finds its way back to one.
func (g *Guard) markComesBack() error {
	if g.p.Screen != nil {
		return nil // there the running system knows its rescue system by the package's signature
	}
	f, err := os.Open(g.p.Rescue)
	if err != nil {
		return err
	}
	defer f.Close()
	id := make([]byte, 32)
	if _, err := f.ReadAt(id, 576); err != nil {
		return err
	}
	mark := hex.EncodeToString(id)
	if firstLine(filepath.Join(g.p.Store, returnsMark)) == mark {
		return nil
	}
	return g.Put(returnsMark, []byte(mark+"\n"), 0o644)
}

// JoinOnce joins one of the networks the device knows, within c.JoinFor, leaves the mark that this system comes
// back by itself from having no Wi-Fi, and lets go of the network again. The test start at installation does
// this (tools/linux/init-rescue). Where no network is known or none is joined, no mark is left.
func JoinOnce(ctx context.Context, c *Connection) error {
	known := c.known()
	if len(known) == 0 {
		return errors.New("rescue: no network is known")
	}
	defer c.stop()
	up, err := c.join(ctx, known, nil, false)
	if err != nil {
		return err
	}
	if !up {
		return errors.New("rescue: no network was joined")
	}
	return c.Guard.markComesBack()
}

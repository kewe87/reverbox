//go:build reverbox && !dot

// Package tailscale is not built into the Reverbox edition: Tailscale comes as an add-on there. The
// add-on's interface is found by its name as ever (feature/web). The settings a build with it saved are
// left as they are.
package tailscale

import (
	"context"
	"errors"
)

var errNone = errors.New("tailscale: not built into this edition; install the add-on")

// Status is where the built-in Tailscale stands, always the zero one here.
type Status struct {
	On      bool
	Running bool
	State   string
	Name    string
	IP      string
	Control string
	Problem string
}

// Feature is the Tailscale that is not there.
type Feature struct{}

var none Feature

// Get is that Tailscale.
func Get() *Feature { return &none }

// Available is whether it can run here: it cannot. A variable, as where it can.
var Available = func() bool { return false }

func (f *Feature) State() Status                               { return Status{} }
func (f *Feature) SetOn(bool) error                            { return errNone }
func (f *Feature) Login(context.Context, string, string) error { return errNone }

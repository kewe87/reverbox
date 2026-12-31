//go:build !linux

package sandbox

import (
	"errors"
	"os/exec"
)

var errLinux = errors.New("boxes are built on Linux")

// Launch is nothing outside Linux.
type Launch struct{}

// New prepares nothing.
func New(Config) *Launch { return &Launch{} }

// Start refuses.
func (l *Launch) Start(func(*exec.Cmd)) (*exec.Cmd, error) { return nil, &SetupError{errLinux.Error()} }

// Ready refuses.
func (l *Launch) Ready() (Report, error) { return Report{}, &SetupError{errLinux.Error()} }

// ChildMain does nothing.
func ChildMain() {}

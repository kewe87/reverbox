//go:build !linux

package main

import "errors"

var keyState = func(string) (bits [keyBytes]byte, err error) {
	return bits, errors.New("no input devices on this system")
}

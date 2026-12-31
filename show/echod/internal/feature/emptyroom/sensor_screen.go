//go:build !dot

package emptyroom

import esphome "github.com/ygelfand/go-esphome-device"

// Presence sensor is put up, and followed, by feature/presence on a device with a screen (room.go), where
// the screen goes by it too.
func newSensorEntity(*Room) *esphome.Text { return nil }

func follow(string) {}

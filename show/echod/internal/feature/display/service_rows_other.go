//go:build !panel && !dot

package display

import "time"

// Only a panel has an app to restart.
func serviceRows(time.Time) []settingRow { return nil }

func serviceTap(string) {}

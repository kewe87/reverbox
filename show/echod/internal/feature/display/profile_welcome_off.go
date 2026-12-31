//go:build !reverbox && !dot && !spot

package display

// Without a profile first run's cards are drawn as they are (profile_welcome_reverbox.go).
func (r *renderer) welcomeGround() {}

//go:build !reverbox && !dot

package display

// Without a profile every row is drawn (component/profile.go).

func profileCard(v cardView) cardView { return v }

func (d *Display) profileTap(string) bool { return false }

func profileSaid(_, line string) string { return line }

// valueRoom is how much of a row's room its words leave for the value beside them; without a profile
// they leave it none, and the value takes what they do not fill.
func valueRoom(int, int) int { return 0 }

// welcomeInset is how far the welcome card stands in from its usual edges, top and foot: without a
// profile it fills the panel's height.
func welcomeInset(int, int) int { return 0 }

//go:build reverbox && !dot && !spot

package display

// welcomeGround puts the Jarvis skin's ground and palette under first run's cards. First run's frames
// are drawn apart from the pages (frame), so nothing else has put the skin on them.
func (r *renderer) welcomeGround() {
	if skin() != skinJarvis {
		return
	}
	applyTheme(current())
	fillCanvas(r.dst, walnut)
	r.skinBackdrop(scene{})
}

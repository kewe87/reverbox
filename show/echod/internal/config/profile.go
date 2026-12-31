package config

// Profile is what an edition of the firmware built with a profile (the reverbox build tag,
// component/profile_reverbox.go) keeps. A build without one never writes it.
type Profile struct {
	// ShowAll brings back the settings the profile keeps out of sight.
	ShowAll bool `json:"show_all,omitempty"`
}

type ProfileWriter struct{ st *Store }

func (w Writer) Profile() ProfileWriter { return ProfileWriter(w) }

// ShowAll saves whether every setting is shown.
func (w ProfileWriter) ShowAll(on bool) error {
	return w.st.Update(func(c *Config) { c.Profile.ShowAll = on })
}

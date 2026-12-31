package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A settings file that already says is read as it says, either way, and one that does not takes the
// edition's default. A choice saved comes back at the next start.
func TestDeafInRepliesFromTheSettingsFile(t *testing.T) {
	for _, c := range []struct {
		why, file string
		want      bool
	}{
		{"saved true", `{"wake":{"deaf_in_replies":true}}`, true},
		{"saved false", `{"wake":{"deaf_in_replies":false}}`, false},
		{"not saved", `{"wake":{}}`, defaultDeafInReplies},
		{"no wake section", `{}`, defaultDeafInReplies},
	} {
		path := filepath.Join(t.TempDir(), "state.json")
		if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Get().Wake.DeafInReplies; got != c.want {
			t.Errorf("%s: deaf in replies %v, want %v", c.why, got, c.want)
		}
	}

	for _, v := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "state.json")
		st, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Set().DeafInReplies(v); err != nil {
			t.Fatal(err)
		}
		again, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := again.Get().Wake.DeafInReplies; got != v {
			t.Errorf("saved %v, read back %v", v, got)
		}
	}
}

package addons

import "github.com/HuskerMinion/techo5/echod/internal/lib/hook"

// Crash is an add-on's program having ended on its own with an error.
type Crash struct {
	ID, Version string
	Status      string // how it ended, as os/exec says it
	Pid         int
	Log         []string // the end of its log as it died
}

// Crashed is told of every one (feature/crashreport). Listeners run on the add-on's supervisor and
// must not block.
var Crashed hook.Hook[Crash]

// crashLines is how much of an add-on's log goes with its crash.
const crashLines = 200

// crashed tells of the exit of a program that was not asked to stop; err is what Wait returned.
func crashed(rec record, dir string, pid int, err error) {
	if err == nil || Crashed.Listeners() == 0 {
		return
	}
	Crashed.Emit(Crash{ID: rec.ID, Version: rec.Version, Status: err.Error(), Pid: pid,
		Log: tailLog(dir+"/log", crashLines)})
}

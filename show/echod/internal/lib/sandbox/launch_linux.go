//go:build linux

package sandbox

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// self is the daemon's own binary.
var self = "/proc/self/exe"

// buildWait is how long building a box may take.
const buildWait = 30 * time.Second

// Launch is one start of a boxed program, in two steps: Start, which may have to happen on a thread
// of the caller's own (parent death signals, nice levels), and Ready.
type Launch struct {
	cfg     Config
	status  *os.File
	missing []string
}

// New prepares a start of cfg's program.
func New(cfg Config) *Launch { return &Launch{cfg: cfg} }

// Start starts the child that builds the box. set gives the command its output and what else the
// caller wants of it; its SysProcAttr is this package's but for Setpgid.
func (l *Launch) Start(set func(*exec.Cmd)) (*exec.Cmd, error) {
	flags := []uintptr{unix.CLONE_NEWNS | unix.CLONE_NEWPID, unix.CLONE_NEWNS}
	var err error
	for i, f := range flags {
		var cmd *exec.Cmd
		cmd, err = l.start(set, f)
		if err == nil {
			if i > 0 {
				l.missing = append(l.missing, "process namespace")
			}
			return cmd, nil
		}
		if !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.ENOSYS) {
			break
		}
	}
	return nil, &SetupError{err.Error()}
}

func (l *Launch) start(set func(*exec.Cmd), flags uintptr) (*exec.Cmd, error) {
	cfgR, cfgW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	statusR, statusW, err := os.Pipe()
	if err != nil {
		cfgR.Close()
		cfgW.Close()
		return nil, err
	}
	cmd := exec.Command(self)
	cmd.Args = []string{Arg0}
	cmd.Env = []string{}
	cmd.ExtraFiles = []*os.File{cfgR, statusW} // configFD, statusFD
	// No Pdeathsig here: in a new process namespace Go's check of the parent would see none. The child
	// sets its own once it has changed user.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Cloneflags: flags}
	set(cmd)
	err = cmd.Start()
	cfgR.Close()
	statusW.Close()
	if err != nil {
		cfgW.Close()
		statusR.Close()
		return nil, err
	}
	go func(c Config) {
		_ = json.NewEncoder(cfgW).Encode(c)
		cfgW.Close()
	}(l.cfg)
	l.status = statusR
	return cmd, nil
}

// Ready returns once the program has taken over from the child, with what had to be left out, or with
// why it did not; then the caller waits for the command as for any other.
func (l *Launch) Ready() (Report, error) {
	defer l.status.Close()
	_ = l.status.SetReadDeadline(time.Now().Add(buildWait))
	r := Report{Missing: slices.Clone(l.missing)}
	s := bufio.NewScanner(io.LimitReader(l.status, 64<<10))
	for s.Scan() {
		what, text, _ := strings.Cut(s.Text(), " ")
		switch what {
		case "missing":
			r.Missing = append(r.Missing, text)
		case "error":
			return r, &SetupError{text}
		}
	}
	if err := s.Err(); err != nil {
		return r, &SetupError{"building it did not finish: " + err.Error()}
	}
	return r, nil
}

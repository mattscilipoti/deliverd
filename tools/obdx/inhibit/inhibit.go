// Package inhibit asks systemd-logind not to suspend the machine, so a laptop that sits idle in
// the car does not go to sleep (and drop the adapter) in the middle of a recorded drive.
//
// It runs `systemd-inhibit ... cat` as a child. The lock lasts as long as the child lives, and the
// child lives until its standard input closes: Release closes it, and so does the death of this
// program, so a crashed recorder can never leave the machine unable to sleep.
package inhibit

import (
	"fmt"
	"io"
	"os/exec"
	"time"
)

// Lock is a held sleep lock.
type Lock struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	gone chan struct{} // closed once the child has exited and been reaped
}

// Available says whether systemd-inhibit is installed here.
func Available() bool {
	_, err := exec.LookPath("systemd-inhibit")
	return err == nil
}

// Take blocks suspend and idle-suspend until Release. why is shown by `systemd-inhibit --list`.
// Closing the lid is a separate setting and is not blocked.
func Take(why string) (*Lock, error) {
	path, err := exec.LookPath("systemd-inhibit")
	if err != nil {
		return nil, fmt.Errorf("systemd-inhibit not found")
	}
	cmd := exec.Command(path, "--what=sleep:idle", "--who=obdx", "--why="+why, "--mode=block", "cat")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// systemd-inhibit exits at once when logind refuses (no permission, no session bus): catch that.
	died := make(chan error, 1)
	gone := make(chan struct{})
	go func() { died <- cmd.Wait(); close(gone) }()
	select {
	case err := <-died:
		return nil, fmt.Errorf("systemd-inhibit exited at once (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	return &Lock{cmd: cmd, in: in, gone: gone}, nil
}

// Release lets the machine sleep again. It is safe to call twice.
func (l *Lock) Release() {
	if l == nil || l.in == nil {
		return
	}
	l.in.Close()
	l.in = nil
	// Take's goroutine is already waiting on the child; nothing more to reap here.
}

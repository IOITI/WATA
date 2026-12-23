package process

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// Child is a program that was started beside this one: a backtest, a study, a download. It gives way by itself (Yield), and
// says what it does in a file.
type Child struct {
	command *exec.Cmd
	ended   chan struct{}
	exit    Exit
}

// Start starts a program from a folder. What it prints and what it complains of are added to the output file, and it is
// given nothing to read. Its environment is this program's.
func Start(command []string, folder, output string) (*Child, error) {
	log, err := os.OpenFile(output, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // read by the services beside
	if err != nil {
		return nil, err
	}
	defer log.Close()                                                                                              //nolint:errcheck // the child has its own
	child := &Child{command: exec.Command(command[0], command[1:]...), ended: make(chan struct{}), exit: NotEnded} //nolint:gosec,noctx // one of WATA's programs, which its owner stops
	child.command.Dir, child.command.Stdout, child.command.Stderr = folder, log, log
	if err := child.command.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", command[0], err)
	}
	go func() {
		_ = child.command.Wait() // how it ended is read below
		child.exit = ExitOf(child.command.ProcessState)
		close(child.ended)
	}()
	return child, nil
}

// Ended is closed once the program has ended.
func (c *Child) Ended() <-chan struct{} { return c.ended }

// Exit is how it ended, NotEnded while it runs.
func (c *Child) Exit() Exit {
	select {
	case <-c.ended:
		return c.exit
	default:
		return NotEnded
	}
}

// Terminate asks it to stop, and Kill stops it. One that has ended already is left alone.
func (c *Child) Terminate() { _ = c.command.Process.Signal(syscall.SIGTERM) }

// Kill stops it at once.
func (c *Child) Kill() { _ = c.command.Process.Kill() }

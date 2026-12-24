package front

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// child is the Python console.
type child struct {
	command *exec.Cmd
	ended   chan struct{} // closed once it has ended, err then set
	err     error
}

// startChild starts it on this machine's port, its output the container's.
func startChild(port int) (*child, error) {
	words := python()
	for i, word := range words {
		words[i] = strings.ReplaceAll(word, "{port}", strconv.Itoa(port))
	}
	command := exec.Command(words[0], words[1:]...) //nolint:gosec // WATA's own program
	command.Env = append(os.Environ(), Behind+"="+strconv.Itoa(port))
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("the Python console could not be started: %w", err)
	}
	started := &child{command: command, ended: make(chan struct{})}
	go func() {
		started.err = command.Wait()
		close(started.ended)
	}()
	return started, nil
}

// answers waits until it takes a connection.
func (c *child) answers(ctx context.Context, address string) error {
	for {
		if reached, err := new(net.Dialer).DialContext(ctx, "tcp", address); err == nil {
			return reached.Close()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.ended:
			return fmt.Errorf("the Python console ended: %w", cmpError(c.err))
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// terminate hands Docker's stop on.
func (c *child) terminate() { _ = c.command.Process.Signal(syscall.SIGTERM) }

// stop ends it, if it still runs: asked first, killed after its time.
func (c *child) stop() {
	select {
	case <-c.ended:
		return
	default:
	}
	c.terminate()
	select {
	case <-c.ended:
	case <-time.After(leaving):
		_ = c.command.Process.Kill()
		<-c.ended
	}
}

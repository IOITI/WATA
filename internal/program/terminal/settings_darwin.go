package terminal

import "golang.org/x/sys/unix"

// The requests that read a terminal's settings, and that set them once what was written is out, what was typed and not
// read thrown away.
const getSettings, setSettings = unix.TIOCGETA, unix.TIOCSETAF

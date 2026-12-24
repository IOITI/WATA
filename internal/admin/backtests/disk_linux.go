package backtests

import (
	"io/fs"
	"syscall"
	"time"
)

// readAt is when a file was read last, as its disk says it.
func readAt(info fs.FileInfo) time.Time {
	if of, is := info.Sys().(*syscall.Stat_t); is {
		return time.Unix(of.Atim.Unix())
	}
	return info.ModTime()
}

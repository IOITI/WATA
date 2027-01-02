// Package prices is wataprices, four commands asked by hand beside the price recorder: Export writes what it recorded as a
// file, Probe says whether Saxo gives this account a price for an instrument, Tradable what Saxo answers about the turbos
// WATA buys, without ever ordering one, and History which past prices of turbos Saxo still gives.
//
// Each is given its arguments and where to write, and gives its exit code: 0 once it is done, 1 when something failed, 2 for
// arguments it does not take, 10 without a configuration, 130 when Ctrl-C ended it (the end of its context).
package prices

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
)

const (
	done         = 0
	failed       = 1
	misused      = 2
	unconfigured = 10
	interrupted  = 130
)

// role is the service whose credentials and login the commands use: they run in its container.
const role = "price_recorder"

// folder is where a file goes that is given no path, under the container's own folder.
const folder = "var/lib/price_export"

// run does what a command is asked, on the configuration of its container. What goes wrong meanwhile is told in the log given,
// the terminal's, and what ends the command under it, cleaned as its lines are.
func run(ctx context.Context, log *logging.Log, wrong io.Writer, do func(ctx context.Context, c *config.Config, log *logging.Log) error) int {
	path := os.Getenv("WATA_CONFIG_PATH")
	if path == "" {
		fmt.Fprintln(wrong, "WATA_CONFIG_PATH not set")
		return unconfigured
	}
	c, err := config.Load(path)
	if err == nil {
		for _, warning := range c.Warnings {
			logging.Named(log.Logger, "src.configuration").Warn(warning)
		}
		err = do(ctx, c, log)
	}
	switch {
	case err == nil:
		return done
	case ctx.Err() != nil:
		return interrupted
	}
	fmt.Fprintln(wrong, log.Secrets.Redact(err.Error()))
	return failed
}

// compressed writes a file through gzip, in a folder made when it is not there. What is written before a failure stays.
func compressed(path string, write func(to *bufio.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { //nolint:gosec // as Python makes them
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	packed, err := gzip.NewWriterLevel(file, gzip.BestCompression)
	if err != nil {
		return err
	}
	packed.ModTime = time.Now()
	if name := strings.TrimSuffix(filepath.Base(path), ".gz"); !strings.ContainsFunc(name, func(r rune) bool { return r > 0xff }) {
		packed.Name = name // which gzip writes in Latin-1, or not at all
	}
	to := bufio.NewWriterSize(packed, 1<<16)
	return errors.Join(write(to), to.Flush(), packed.Close(), file.Close())
}

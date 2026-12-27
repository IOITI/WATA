// Command wata-away has one of the console's programs run on the server that waits, and ends as it ended:
//
//	wata-away --place FOLDER [--place FILE] --files settings,history -- /app/bin/wata-backtest --run FOLDER ...
//
// When the other server cannot run it, or not to its end, this becomes that program, which then runs here. With --or-say, it ends
// with the code elsewhere.Here instead.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/IOITI/wata/internal/elsewhere"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
)

func main() { os.Exit(run()) }

func run() int {
	away := elsewhere.Away{Version: program.Version(), Output: os.Stdout}
	flag.Func("place", "a `file` or folder that the program reads and writes", func(place string) error {
		away.Places = append(away.Places, place)
		return nil
	})
	flag.Func("files", "the `sets` of files that it reads beside", func(sets string) error {
		away.Files = strings.Split(sets, ",")
		return nil
	})
	flag.StringVar(&away.Socket, "socket", "/run/wata-console/"+elsewhere.Socket, "what leads to the other console")
	flag.StringVar(&away.Answer, "answer", "", "the `place` where the program says why it came to nothing")
	flag.DurationVar(&away.Within, "within", 0, "how long it may wait there for the copy")
	flag.IntVar(&away.Room, "room-mb", 0, "the `megabytes` of memory that it needs free there")
	says := flag.Bool("or-say", false, "end with a code of its own when it is to run here, instead of becoming it")
	flag.Parse()
	command := flag.Args()
	if len(command) == 0 {
		fmt.Fprintln(os.Stderr, "wata-away: the program is not said")
		return 2
	}
	away.Program, away.Arguments = filepath.Base(command[0]), command[1:]

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	exit, err := process.Exit(0), error(nil)
	if away.Database, err = written(ctx); err != nil {
		fmt.Printf("It runs on this server: %s\n", err)
	} else {
		exit, err = away.Run(ctx)
	}
	switch {
	case ctx.Err() != nil || exit < 0: // it was stopped
		return 1
	case err == nil:
		return int(exit)
	case *says:
		return elsewhere.Here
	}
	stop()
	err = syscall.Exec(command[0], command, os.Environ()) //nolint:gosec // what the console asked for
	fmt.Fprintf(os.Stderr, "%s: %s\n", command[0], err)
	return 1
}

// written is how far this server's database is written.
func written(ctx context.Context) (string, error) {
	c, err := program.Config()
	if c == nil {
		return "", errors.Join(err, errors.New("There is no configuration to read the database by."))
	}
	db, err := postgres.ForLooking(c, 1, slog.New(slog.DiscardHandler))
	if err != nil {
		return "", err
	}
	defer db.Close()
	return db.Written(ctx)
}

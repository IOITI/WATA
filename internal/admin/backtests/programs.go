package backtests

import (
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/program"
)

// The programs that make a run, and that measure the turbos.
const (
	runProgram     = "wata-backtest"
	measureProgram = "wata-turbo-model"
)

// Child is a program under way.
type Child interface {
	Ended() <-chan struct{}
	Exit() process.Exit
	Terminate() // asks it to stop
	Kill()
}

// Start starts one of WATA's programs with its arguments, what it prints added to a file.
type Start func(name string, arguments []string, output string) (Child, error)

// Before is what stands before a program to have it run on another server, given the files and folders that it writes: nothing
// when it is to run here.
type Before func(places []string) []string

// startProgram starts it here, where what stands before it may have it run elsewhere.
func (b Before) startProgram(name string, arguments []string, output string) (Child, error) {
	path, err := program.Beside(name)
	if err != nil {
		return nil, err
	}
	command := append([]string{path}, arguments...)
	if b != nil {
		var places []string
		for i, one := range arguments[:len(arguments)-1] {
			if one == "--run" || one == "--out" {
				places = append(places, arguments[i+1])
			}
		}
		command = append(b(places), command...)
	}
	child, err := process.Start(command, program.Root(), output)
	if err != nil {
		return nil, err
	}
	return child, nil
}

// arguments are what makes a run.
func (r *Runs) arguments(run folder, turbos string) []string {
	arguments := []string{"--run", string(run), "--data"}
	if files, are := strings.CutPrefix(r.Data, "files:"); turbos != modelled {
		arguments = append(arguments, r.Data)
	} else {
		// Turbos made up from the index, by the measure the run keeps; the index is read where the recorded days are.
		arguments = append(arguments, "model:"+run.file(modelFile))
		if are {
			arguments = append(arguments, "--files", files)
		}
	}
	return append(arguments, "--prices", r.Prices, "--node", r.Node, "--low-priority",
		// The runner's answers, read back by the runs of the same script on the same days.
		"--signal-cache", filepath.Join(r.Folder, cacheFolder), "--code", r.Code)
}

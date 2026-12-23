package replay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
)

// The runner's answers are kept in files, one for each day run, named after all that decides it: the script with its
// libraries and inputs, its chart, its bars and the runner itself. What only changes what WATA makes of the alerts, as
// another setting of a backtest or another mapping, reads them back.
//
// Python keeps the same files under the same names, letter for letter: a run made by either reads the other's.

// answersFormat is raised when what is kept of a run changes: every answer kept before is then left alone.
const answersFormat = 1

// whatAnswers tells one runner from another: its command and its own program. The heap it is given is left out: a study
// gives it a smaller one than a backtest, and reads the same answers.
func whatAnswers(command []string) (string, error) {
	var parts []string
	for _, part := range command {
		if !strings.HasPrefix(part, "--max-old-space-size") {
			parts = append(parts, part)
		}
	}
	program, err := os.ReadFile(command[len(command)-1])
	if err != nil {
		return "", err
	}
	return digest(append(pyjson.MustMarshal(parts, pyjson.Style{}), program...)), nil
}

func digest(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

// answer is what the runner says of a load, or said of the same one before.
func (s *Session) answer(ctx context.Context, load *runner.Load) (*runner.Answer, error) {
	if s.options.Kept == "" || load.Detail {
		s.ran++
		return s.runner.Load(ctx, load)
	}
	path, err := s.place(load)
	if err != nil {
		return nil, err
	}
	if text, err := os.ReadFile(path); err == nil {
		if said, err := pyjson.Unmarshal(text); err == nil {
			if kept, is := said.(*pyjson.Object); is {
				s.back++
				return runner.ReadAnswer(kept), nil
			}
		}
	}
	s.asked = false
	answer, err := s.runner.Load(ctx, load)
	if err != nil {
		return nil, err
	}
	s.ran++
	if s.asked {
		return answer, nil // it depends on the other series too
	}
	return answer, keep(path, answer.Said)
}

// place is the file the answer to a load is kept in.
func (s *Session) place(load *runner.Load) (string, error) {
	made, err := runner.Text(load.Bars, false)
	if err != nil {
		return "", err
	}
	decides := load.Message(digest(made)).Set("format", answersFormat).Set("runner", s.answers)
	text, err := pyjson.Marshal(decides, pyjson.Style{SortKeys: true})
	if err != nil {
		return "", err
	}
	name := digest(text)
	return filepath.Join(s.options.Kept, name[:2], name+".json"), nil
}

// keep writes an answer whole or not at all, under a name of this process first: backtests side by side may keep the same.
func keep(path string, said *pyjson.Object) error {
	text, err := pyjson.Marshal(said, pyjson.Style{})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	partial := fmt.Sprintf("%s.%d.part", path, os.Getpid())
	if err := os.WriteFile(partial, text, 0o666); err != nil {
		return err
	}
	return os.Rename(partial, path)
}

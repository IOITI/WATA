package runnertest

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// play is the runner playing the part a file holds, as conformance/reference/pine_runs.py has it played to Python: for each
// line it is told, a list of what it does. The lines are kept beside the part.
func play(path string) error {
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	part, err := pyjson.Unmarshal(text)
	if err != nil {
		return err
	}
	kept, err := os.OpenFile(path+".heard", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	told, number := bufio.NewReader(os.Stdin), ""
	for _, steps := range part.([]any) {
		line, err := told.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return nil // nobody is left to answer
		} else if err != nil {
			return err
		}
		if _, err := kept.WriteString(line); err != nil {
			return err
		}
		message, err := pyjson.UnmarshalString(line)
		if err != nil {
			return err
		}
		if id := message.(*pyjson.Object).Get("id"); id != nil {
			number = pytext.Str(id)
		}
		for _, step := range steps.([]any) {
			if err := do(step.([]any), number); err != nil {
				return err
			}
		}
	}
	for err == nil {
		_, err = told.ReadString('\n')
	}
	return nil
}

func do(step []any, number string) error {
	text, _ := step[1].(string)
	text = strings.ReplaceAll(text, "@id", number)
	switch kind := step[0].(string); kind {
	case "say":
		_, err := os.Stdout.WriteString(text + "\n")
		return err
	case "say bytes":
		_, err := os.Stdout.Write(bytesOf(text))
		return err
	case "complain":
		_, err := os.Stderr.Write(bytesOf(text))
		return err
	case "exit":
		syscall.Exit(int(step[1].(int64)))
	case "be killed":
		return syscall.Kill(os.Getpid(), syscall.SIGKILL)
	case "say what it is given":
		folder, err := os.Getwd()
		if err != nil {
			return err
		}
		_, err = fmt.Printf(`{"id": %s, "ok": true, "folder": %s, "environment": %d}`+"\n", number, pyjson.MustMarshal(folder, pyjson.Style{}), len(os.Environ()))
		return err
	case "say much":
		_, err := os.Stdout.Write(append(bytes.Repeat([]byte("x"), int(step[1].(int64))), '\n'))
		return err
	case "hear no more":
		return os.Stdin.Close()
	case "say no more":
		return os.Stdout.Close()
	case "stay":
		time.Sleep(time.Minute)
	default:
		return errors.New("no such step: " + kind)
	}
	return nil
}

// bytesOf are those of a text that writes each byte as a character.
func bytesOf(text string) []byte {
	var found []byte
	for _, r := range text {
		found = append(found, byte(r))
	}
	return found
}

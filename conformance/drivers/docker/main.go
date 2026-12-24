//go:build conformance

// Command docker stands in for Docker's own, for what a deploy asks of it (watadeploy): it says how it was called to the test
// that made the server up, at the socket WATA_TEST_DOCKER, and prints what the test answers
// (conformance/fakes/docker_command.py). Nothing of it is Docker, nor reaches one.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"slices"
	"syscall"
)

type call struct {
	Words   []string `json:"words"`
	From    string   `json:"from"`
	Given   []string `json:"given"` // its environment
	Read    []byte   `json:"read"`  // what it was given to read, for a command that reads
	Caller  int      `json:"caller"`
	Hangups bool     `json:"hangups"` // whether one would end it
}

type answer struct {
	Code  int    `json:"code"`
	Out   []byte `json:"out"`
	Wrong []byte `json:"wrong"`
}

func main() {
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "the stand-in for Docker:", err)
		os.Exit(99)
	}
	os.Exit(code)
}

func run() (int, error) {
	from, err := os.Getwd()
	if err != nil {
		return 0, err
	}
	asked := call{Words: os.Args[1:], From: from, Given: os.Environ(), Caller: os.Getppid(), Hangups: !signal.Ignored(syscall.SIGHUP)}
	if slices.Contains(asked.Words, "-i") {
		if asked.Read, err = io.ReadAll(os.Stdin); err != nil {
			return 0, err
		}
	}
	test, err := net.Dial("unix", os.Getenv("WATA_TEST_DOCKER"))
	if err != nil {
		return 0, err
	}
	defer test.Close()
	if err := json.NewEncoder(test).Encode(asked); err != nil {
		return 0, err
	}
	var a answer
	if err := json.NewDecoder(test).Decode(&a); err != nil {
		return 0, err
	}
	os.Stdout.Write(a.Out)
	os.Stderr.Write(a.Wrong)
	return a.Code, nil
}

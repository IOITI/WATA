package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/release/shipped"
)

// What watadeploy asks an image, run in it: a release before any container has it, and a service that has just started.

// checkImage says whether the release this program is of would run here, on config.json as it is.
func checkImage(ctx context.Context, out, wrong io.Writer) int {
	path := cmp.Or(os.Getenv("WATA_CONFIG_PATH"), configPath)
	of := func(section string, read func(*config.Config) error) shipped.Check {
		return shipped.Check{Of: section + " of config.json", Look: func(context.Context) (string, error) {
			c, err := config.Load(path)
			if err != nil {
				return "", err
			}
			return "", read(c)
		}}
	}
	checks := append(shipped.Checks(program.Root()),
		shipped.Check{Of: "config.json, as every service reads it", Look: func(context.Context) (string, error) { return "", check(path) }},
		of("admin", func(c *config.Config) error { _, err := admin.SettingsFrom(c); return err }),
		of("trade.config.price_recorder", func(c *config.Config) error { _, err := history.RecorderFrom(c); return err }),
		of("trade.config.capital_feed", func(c *config.Config) error { _, err := capital.ReadSettings(c); return err }),
		of("trade.config.ta_engine", func(c *config.Config) error { _, err := pine.ReadEngineSettings(c); return err }),
		shipped.Check{Of: "the Pine runner runs, confined", Look: func(ctx context.Context) (string, error) {
			made, err := runner.Try(ctx, pine.Node, theRunner(), onlyWarnings(wrong))
			if err != nil {
				return "", err
			}
			return string(pyjson.MustMarshal(made, pyjson.Style{})), nil
		}},
	)
	if !shipped.Say(ctx, checks, out) {
		return 1
	}
	return 0
}

func sayManifest(ctx context.Context, given []string, out, wrong io.Writer) int {
	root := program.Root()
	if len(given) > 0 {
		root = given[1]
	}
	found, err := shipped.Manifest(ctx, root)
	if err != nil {
		fmt.Fprintln(wrong, "What this release runs cannot be said:", err)
		return 1
	}
	fmt.Fprintf(out, "%s\n", pyjson.MustMarshal(found, pyjson.Style{SortKeys: true}))
	return 0
}

// sayAnswer says how a server of this machine answers an address: a refusal is an answer, silence is none.
func sayAnswer(ctx context.Context, address string, out, wrong io.Writer) int {
	client := ask.New(10*time.Second, 0)
	defer client.Close()
	answer, err := client.Do(ctx, ask.Request{Method: http.MethodGet, URL: address})
	if err != nil {
		fmt.Fprintln(wrong, "No answer:", err)
		return 1
	}
	fmt.Fprintln(out, answer.Status)
	return 0
}

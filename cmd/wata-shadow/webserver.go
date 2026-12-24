package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"sync"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/shadow"
	"github.com/IOITI/wata/internal/webserver"
)

// listenVariable names another port of this machine for the shadow's web server.
const listenVariable = "WATA_SHADOW_LISTEN"

// runWeb serves a web server of the shadow's own on this machine alone, and gives it what the live one took.
func runWeb(ctx context.Context, b *shadow.Beside) error {
	listen := cmp.Or(os.Getenv(listenVariable), "127.0.0.1:8089")
	if err := shadow.Loopback(listen); err != nil {
		return err
	}
	live := b.Config.Text("trade.config.signal_polling.service_url", "")
	if live == "" {
		return errors.New("trade.config.signal_polling.service_url names no live web server")
	}
	reader := program.Credentials(b.Role.Name, b.Live, b.Config, b.Log)
	reader.Keys = b.Keys
	credentials, err := reader.Read(ctx)
	if err != nil {
		return err
	}
	within, stop := context.WithCancel(ctx)
	defer stop()
	var relaying sync.WaitGroup
	relay := &shadow.Relay{Live: live, Shadow: listen, Token: reader.WebTokens(credentials).Internal, Log: b.Log.Logger, Compared: b.Compared}
	relaying.Go(func() {
		if err := relay.Run(within); err != nil {
			b.Log.Error("The relay ended: " + err.Error())
		}
	})
	defer relaying.Wait()
	defer stop()
	return webserver.Service(listen)(ctx, b.Config, b.Log)
}

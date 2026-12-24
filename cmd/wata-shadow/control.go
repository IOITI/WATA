package main

import (
	"cmp"
	"context"
	"os"
	"strings"

	"github.com/IOITI/wata/internal/control"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/shadow"
)

// runControl looks at WATA's containers as the control service does, and asks the live one what it says of them.
func runControl(ctx context.Context, b *shadow.Beside) error {
	content, err := os.ReadFile(cmp.Or(os.Getenv("WATA_CONTROL_TOKEN_FILE"), "/run/secrets/service_control_token"))
	if err != nil {
		return err
	}
	token := strings.TrimSpace(string(content))
	b.Log.Secrets.Register("service_control.token", token)
	socket := cmp.Or(os.Getenv("WATA_CONTROL_DOCKER_SOCKET"), "/var/run/docker.sock")
	(&shadow.Containers{
		Live:  cmp.Or(os.Getenv("WATA_SHADOW_CONTROL_URL"), "http://service_control1:8090"),
		Token: token, Compared: b.Compared,
		Look: func(ctx context.Context) (*pyjson.Object, error) { return control.States(ctx, socket) },
	}).Run(ctx)
	return nil
}

package admin

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/credentials"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// configuration puts together the pages of config.json, and those of the credentials.
func (c *console) configuration() {
	c.editor = &editor.Editor{Path: c.ConfigPath, Log: c.as("config_editor"), Checks: []func(*config.Config) error{
		func(candidate *config.Config) error { _, err := history.RecorderFrom(candidate); return err },
		func(candidate *config.Config) error { _, err := capital.ReadSettings(candidate); return err },
		func(candidate *config.Config) error { _, err := pine.ReadEngineSettings(candidate); return err },
		func(candidate *config.Config) error { _, err := SettingsFrom(candidate); return err },
	}}
	c.add(&editor.Pages{
		Editor: c.editor, Desk: c.desk,
		Live:    c.indicesLive,
		Restart: func(ctx context.Context) bool { return c.operator.restartRequired(ctx, "") },
	})
	c.add(&credentials.Pages{
		Vault: c.vault, Desk: c.desk,
		TryKey: func(context.Context, string) (bool, string) {
			return false, "The Claude API is not asked from here yet"
		},
	})
}

// setAt leads to where a parameter is set: the heading of its block.
func setAt(path string) any {
	if link := catalog.Link(path, true); link != nil {
		return link
	}
	return nil
}

// written is config.json as it is now: it may have been saved since the console started.
func (c *console) written() (*pyjson.Object, error) { return jsonfile.Object(c.ConfigPath) }

// indicesLive are the indices that a signal rule is live on, each once.
func (c *console) indicesLive() []string {
	return slices.Compact(slices.Sorted(slices.Values(c.liveIndices())))
}

// liveIndices are those of the signal rules that are live, in their order.
func (c *console) liveIndices() []string {
	file, err := jsonfile.Object(filepath.Join(c.Scripts, "rules.json"))
	if err != nil {
		return nil
	}
	list, _ := file.Get("rules").([]any)
	var live []string
	for _, one := range list {
		if rule, is := one.(*pyjson.Object); is && rule.Get("mode") == "live" {
			index, _ := rule.Get("indice").(string)
			live = append(live, index)
		}
	}
	return live
}

// feedsState is what the Capital.com feed last wrote of itself, nil when it never ran.
func (c *console) feedsState(ctx context.Context) (*pyjson.Object, error) {
	rows, err := c.reader.Objects(ctx, "SELECT updated_at, started_at, version, environment, state, detail, figures FROM capital_feed_state WHERE id = 1")
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	state := rows[0]
	if figures, is := state.Get("figures").(*pyjson.Object); !is || figures.Len() == 0 {
		state.Set("figures", &pyjson.Object{})
	}
	return state, nil
}

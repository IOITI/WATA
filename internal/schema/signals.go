package schema

import (
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
)

// Webhook is what a signal follows as the web server takes one, from TradingView or from WATA's own services. It is
// read once: a service asks for it as it starts, since the first signal after a quiet hour is the one that counts.
func Webhook() *Schema { return webhook() }

// TradingAction is what a message follows as the trader handles one: a signal, under the id and the moments that the
// web server gave it.
func TradingAction() *Schema { return tradingAction() }

// They are written out in the order of their words, which the text of an error shows.
var (
	webhook = sync.OnceValue(func() *Schema {
		return mustRead(`{
			"type": "object",
			"properties": {
				"action": {"type": "string", "enum": ["long", "short", "close-long", "close-short", "close-position", "daily_stats"]},
				"indice": {"type": "string"},
				"signal_timestamp": {"type": "string", "pattern": "\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z"},
				"alert_timestamp": {"type": "string", "pattern": "\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z"},
				"confidence": {"type": "number", "minimum": 0, "maximum": 2.0}
			},
			"required": ["action", "indice", "signal_timestamp", "alert_timestamp"]
		}`)
	})
	tradingAction = sync.OnceValue(func() *Schema {
		return mustRead(`{
			"type": "object",
			"properties": {
				"signal_uuid": {"type": "string", "format": "uuid"},
				"action": {"type": "string", "enum": ["long", "short", "close-long", "close-short", "close-position", "ping_saxo_api", "check_positions_on_saxo_api", "daily_stats"]},
				"indice": {"type": "string"},
				"signal_timestamp": {"type": "string", "pattern": "\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z"},
				"alert_timestamp": {"type": "string", "pattern": "\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z"},
				"mqsend_timestamp": {"type": "string", "pattern": "\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(\\.\\d+)?Z"},
				"received_timestamp": {"type": "string", "pattern": "\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(\\.\\d+)?Z"},
				"confidence": {"type": "number", "minimum": 0, "maximum": 2.0}
			},
			"required": ["action", "indice", "signal_timestamp", "alert_timestamp"]
		}`)
	})
)

func mustRead(text string) *Schema {
	contents, err := pyjson.UnmarshalString(text)
	if err != nil {
		panic(err) // it is part of the program
	}
	s, err := Read(contents)
	if err != nil {
		panic(err)
	}
	return s
}

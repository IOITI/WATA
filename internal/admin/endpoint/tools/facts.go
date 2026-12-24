package tools

// The few things of config.json the tools need, read again at each question (the operator may edit it).

import (
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/pyjson"
)

// objectsOf are the objects of a list, however it is held.
func objectsOf(value any) []*pyjson.Object {
	if held, is := value.([]*pyjson.Object); is {
		return held
	}
	var found []*pyjson.Object
	for _, one := range listOf(value) {
		if object, is := one.(*pyjson.Object); is {
			found = append(found, object)
		}
	}
	return found
}

// sequence is a list's values, whatever it holds.
func sequence(value any) []any {
	if list, is := value.([]any); is {
		return list
	}
	held := reflect.ValueOf(value)
	if held.Kind() != reflect.Slice {
		return nil
	}
	list := make([]any, held.Len())
	for i := range list {
		list[i] = held.Index(i).Interface()
	}
	return list
}

func (r *Research) config() *pyjson.Object {
	if r.Config == nil {
		return nil
	}
	config, err := r.Config()
	if err != nil {
		return nil
	}
	return config
}

// market says whether WATA may be trading now by its live rules (market_hours on a weekday); unknown counts as open.
func (r *Research) market(now time.Time) *pyjson.Object {
	hours, err := downloads.TradingHours(r.config())
	if err != nil {
		return pyjson.Obj("open", true, "detail", "The trading hours could not be read: taken as open")
	}
	local := now.In(hours.Zone).Truncate(time.Second)
	return pyjson.Obj("open", hours.Hold(local), "timezone", hours.Zone.String(), "local_time", local.Format("2006-01-02T15:04:05-07:00"),
		"trading_hours", fmt.Sprintf("%02d:00-%02d:00 on weekdays", hours.Start, hours.End))
}

// allowedIndices are those the trader takes, in the order of their names.
func (r *Research) allowedIndices() []string {
	for _, rule := range r.config().In("trade").Objects("rules") {
		if rule.Get("rule_type") == "allowed_indices" {
			names := []string{}
			for name := range rule.In("rule_config").In("indice_ids").Keys() {
				names = append(names, name)
			}
			slices.Sort(names)
			return names
		}
	}
	return []string{}
}

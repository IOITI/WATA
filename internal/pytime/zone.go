package pytime

import (
	_ "embed"
	"errors"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the zones are in the program: the image they run in need have none
)

// zoneNames are the names pytz knows, one a line.
//
//go:embed zones.txt
var zoneNames string

var zones = sync.OnceValue(func() map[string]string {
	names := make(map[string]string, 600)
	for name := range strings.Lines(zoneNames) {
		name = strings.TrimSuffix(name, "\n")
		names[strings.ToLower(name)] = name
	}
	return names
})

// ErrUnknownZone is the refusal of a name that is no timezone's.
var ErrUnknownZone = errors.New("unknown timezone")

// Zone is pytz.timezone(name): the zone of a name such as Europe/Paris, whatever its capitals.
func Zone(name string) (*time.Location, error) {
	known, is := zones()[strings.ToLower(name)]
	if !is {
		return nil, ErrUnknownZone
	}
	return time.LoadLocation(known)
}

// MustZone is Zone of a name the code itself gives.
func MustZone(name string) *time.Location {
	zone, err := Zone(name)
	if err != nil {
		panic("pytime: " + name + ": " + err.Error())
	}
	return zone
}

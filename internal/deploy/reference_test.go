package deploy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// answer is what Python gave, or what it raised.
type answer[T any] struct {
	Want  T      `json:"want"`
	Error string `json:"error"`
}

// is says how an answer differs from Python's.
func (a answer[T]) is(asked string, got T, err error, same func(a, b T) bool) error {
	if err != nil {
		if said := raised(err); said != a.Error {
			return reference.Different(asked, said, a.Error)
		}
		return nil
	}
	if a.Error != "" {
		return reference.Different(asked, got, a.Error)
	}
	if !same(got, a.Want) {
		return reference.Different(asked, got, a.Want)
	}
	return nil
}

func raised(err error) string {
	var crash *Crash
	if errors.As(err, &crash) {
		return crash.Kind + ": " + crash.Said
	}
	return "ValueError: " + err.Error()
}

func equal[T comparable](a, b T) bool { return a == b }

// orNone compares a text, empty for none, with Python's.
func orNone(got, want *string) bool {
	if want == nil {
		return *got == ""
	}
	return *got == *want
}

func configuration(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	config, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return config.(*pyjson.Object)
}

func TestTheHoursAreTheDeploys(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "hours", func(c struct {
		Config   string          `json:"config"`
		Now      reference.Float `json:"now"`
		Calendar *string         `json:"calendar"`
		Hours    answer[[]any]   `json:"hours"`
		Holds    *answer[bool]   `json:"holds"`
		Open     answer[bool]    `json:"open"`
		Trades   answer[bool]    `json:"trades"`
		Closed   answer[*string] `json:"closed"`
	}) error {
		config, now := configuration(t, c.Config), float64(c.Now)
		asked := fmt.Sprintf("%s, at %s", c.Config, pytime.ISO(pytime.FromTimestamp(now, time.UTC)))
		var days *market.DaysCalendar
		switch {
		case c.Calendar == nil:
		case *c.Calendar == "ours":
			days = market.Days()
		default:
			var err error
			if days, err = market.ReadDays(*c.Calendar); err != nil {
				return err
			}
		}
		// Python gives the zone by its name, and finds out only later that it is none.
		hours, err := TradingHours(config)
		if c.Holds != nil && c.Holds.Error != "" {
			if !unanswered(err) {
				return reference.Different("the zone of "+asked, err, c.Holds.Error)
			}
		} else if err := c.Hours.is("the hours of "+asked, []any{hours.Zone.String(), hours.Start, hours.End}, err, func(a, b []any) bool {
			return fmt.Sprint(a...) == fmt.Sprint(b[0], int(b[1].(float64)), int(b[2].(float64)))
		}); err != nil {
			return err
		}
		open, err := MarketOpen(config, now)
		if err := c.Open.is("open? "+asked, open, err, equal); err != nil {
			return err
		}
		trades, err := MayTrade(config, now, days)
		if err := c.Trades.is("may trade? "+asked, trades, err, equal); err != nil {
			return err
		}
		closed, err := ClosedDay(config, now)
		return c.Closed.is("the closed day of "+asked, &closed, err, orNone)
	})
}

func TestTheSchedulersJobsAreTheDeploys(t *testing.T) {
	reference.Each(t, "jobs", func(c struct {
		Config string          `json:"config"`
		Now    reference.Float `json:"now"`
		answer[*string]
	}) error {
		near, err := SchedulerJobNear(configuration(t, c.Config), float64(c.Now))
		var crash *Crash
		if errors.As(err, &crash) {
			said, _, _ := strings.Cut(crash.Said, ", not ") // which hour it was, only Python 3.14 says
			err = &Crash{crash.Kind, said}
		}
		return c.is(fmt.Sprintf("%s, at %v", c.Config, float64(c.Now)), &near, err, orNone)
	})
}

func TestMomentsAreTheDeploys(t *testing.T) {
	reference.Each(t, "moments", func(c struct {
		Text string  `json:"text"`
		Want *string `json:"want"`
	}) error {
		got := "None"
		if moment, is := Moment(c.Text); is {
			got = pytime.ISO(moment)
		}
		want := "None"
		if c.Want != nil {
			want = *c.Want
		}
		if got != want {
			return reference.Different(c.Text, got, want)
		}
		return nil
	})
}

// situation is one as the questions write it.
type situation struct {
	PositionsOpen    *int     `json:"positions_open"`
	PositionsListed  int      `json:"positions_listed"`
	CloseIntents     []string `json:"close_intents"`
	MarketOpen       bool     `json:"market_open"`
	LiveRules        int      `json:"live_rules"`
	BacktestsRunning int      `json:"backtests_running"`
	StudyRunning     bool     `json:"study_running"`
	SchedulerJobNear *string  `json:"scheduler_job_near"`
	AgentRequests    int      `json:"agent_requests"`
}

func (s situation) asked() *Situation {
	near := ""
	if s.SchedulerJobNear != nil {
		near = *s.SchedulerJobNear
	}
	return &Situation{
		PositionsOpen: s.PositionsOpen, PositionsListed: s.PositionsListed, CloseIntents: s.CloseIntents, MarketOpen: s.MarketOpen,
		LiveRules: s.LiveRules, BacktestsRunning: s.BacktestsRunning, StudyRunning: s.StudyRunning, SchedulerJobNear: near, AgentRequests: s.AgentRequests,
	}
}

func TestTheMonitorsFiguresAreReadAsTheDeployDoes(t *testing.T) {
	type said struct {
		Intents []string `json:"intents"`
		Listed  int      `json:"listed"`
	}
	reference.Each(t, "monitored", func(c struct {
		Figures string `json:"figures"`
		answer[said]
	}) error {
		s := &Situation{}
		err := s.Monitored(configuration(t, c.Figures))
		return c.is(c.Figures, said{s.CloseIntents, s.PositionsListed}, err, func(a, b said) bool {
			return slices.Equal(a.Intents, b.Intents) && a.Listed == b.Listed
		})
	})
}

// putOff is what a sale still being tried is said to become: the next monitor goes on with it, which none did in Python.
var putOff = reference.Renamed{Was: "which the restart drops", Is: "which the restart puts off"}

func TestTheGuardsAreTheDeploys(t *testing.T) {
	reference.Each(t, "guards", func(c struct {
		situation
		Written string                `json:"written"`
		Want    map[string][2]*string `json:"want"`
	}) error {
		asked := c.asked()
		if got := string(pyjson.MustMarshal(asked.Object(), pyjson.Style{})); got != c.Written {
			return reference.Different("the situation written", got, c.Written)
		}
		for _, role := range append(slices.Clone(Order), "service_control", "pg_backup", "traefik") {
			want := c.Want[role]
			for i, got := range []string{asked.HoldsRestart(role), asked.HoldsDeploy(role)} {
				said := ""
				if want[i] != nil {
					said = *want[i]
				}
				if got != said {
					return reference.Different(fmt.Sprintf("%s, %s", role, c.Written), got, said)
				}
			}
		}
		return nil
	}, putOff)
}

func TestTheOrderIsTheDeploys(t *testing.T) {
	reference.Each(t, "order", func(c struct {
		Names []string `json:"names"`
		answer[[]string]
	}) error {
		got, err := Ordered(c.Names)
		return c.is(fmt.Sprint(c.Names), got, err, slices.Equal)
	})
}

// fingerprint is one as the questions write it: a file without a digest has null.
type fingerprint struct {
	Code          string             `json:"code"`
	Files         map[string]*string `json:"files"`
	Libraries     string             `json:"libraries"`
	Distributions map[string]string  `json:"distributions"`
	Platform      string             `json:"platform"`
	PlatformSaid  string             `json:"platform_said"`
}

func (f *fingerprint) asked() *Fingerprint {
	if f == nil {
		return nil
	}
	files := map[string]string{}
	for path, digest := range f.Files {
		if files[path] = ""; digest != nil {
			files[path] = *digest
		}
	}
	return &Fingerprint{f.Code, files, f.Libraries, f.Distributions, f.Platform, f.PlatformSaid}
}

type container struct {
	Name          string       `json:"name"`
	Role          string       `json:"role"`
	Kind          string       `json:"kind"`
	Running       bool         `json:"running"`
	Image         string       `json:"image"`
	Version       string       `json:"version"`
	Current       *fingerprint `json:"current"`
	Target        *fingerprint `json:"target"`
	Compose       []string     `json:"compose"`
	ImageSettings bool         `json:"image_settings"`

	// The language that its service runs, of which there were two until 1.2.0: a plan knows of one.
	Runtime string   `json:"runtime"`
	Pinned  string   `json:"pinned"`
	Linked  []string `json:"linked"`
}

func (c container) asked() Container {
	kinds := map[string]Kind{"wata": Service, "backup": Backups, "infrastructure": Infrastructure}
	return Container{
		Name: c.Name, Role: c.Role, Kind: kinds[c.Kind], Running: c.Running, Image: c.Image, Version: c.Version,
		Current: c.Current.asked(), Target: c.Target.asked(), Compose: c.Compose, ComposeGone: c.Compose == nil,
		ImageSettings: c.ImageSettings,
	}
}

func TestThePlansAreTheDeploys(t *testing.T) {
	type planned struct {
		Steps   string   `json:"steps"`
		Summary string   `json:"summary"`
		Said    []string `json:"said"`
	}
	reference.Each(t, "plans", func(c struct {
		Containers []container       `json:"containers"`
		Situation  situation         `json:"situation"`
		Wanted     []string          `json:"wanted"`
		Target     string            `json:"target"`
		Holds      map[string]string `json:"holds"`
		Force      bool              `json:"force"`
		Platform   bool              `json:"platform"`
		answer[planned]
	}) error {
		containers := make([]Container, len(c.Containers))
		for i, one := range c.Containers {
			containers[i] = one.asked()
		}
		steps, err := Plan(containers, c.Situation.asked(), Asked{Wanted: c.Wanted, Target: c.Target, Holds: c.Holds, Force: c.Force, Platform: c.Platform})
		var got planned
		if err == nil {
			objects, said := make([]*pyjson.Object, len(steps)), make([]string, len(steps))
			for i, step := range steps {
				objects[i], said[i] = step.Object(), step.String()
			}
			got = planned{string(pyjson.MustMarshal(objects, pyjson.Style{})), string(pyjson.MustMarshal(Summary(steps), pyjson.Style{})), said}
		}
		return c.is(fmt.Sprintf("a plan of %d containers, wanted %v, force %v", len(containers), c.Wanted, c.Force), got, err, func(a, b planned) bool {
			return a.Steps == b.Steps && a.Summary == b.Summary && slices.Equal(a.Said, b.Said)
		})
	}, putOff, reference.Renamed{Was: "restart (--full)", Is: "restart (watadeploy full)"})
}

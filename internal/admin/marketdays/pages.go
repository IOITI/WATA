package marketdays

import (
	"net/http"
	"regexp"
	"slices"

	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/web"
)

var (
	typeName          = regexp.MustCompile(`^[a-z_]{1,24}$`)
	releaseName       = regexp.MustCompile(`^[A-Z]{2,12}$`)
	configurationName = regexp.MustCompile(`^[0-9a-f]{12}$`)
	assetName         = regexp.MustCompile(`^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$`)
)

// Pages are the Market days of the console.
type Pages struct{ Service *Service }

// Routes puts them behind the console's doors.
func (p Pages) Routes(doors operator.Doors) {
	g := doors.SignedIn
	g.Get("/api/market-days", p.overview)
	g.Get("/api/market-days/today", p.today)
	g.Get("/api/market-days/settings", p.settings)
	g.Put("/api/market-days/settings", p.save)
	g.Get("/api/market-days/calibration", p.calibration)
	g.Post("/api/market-days/recompute", p.recompute, http.StatusAccepted)
	g.Get("/api/market-days/notes", p.notes)
	g.Post("/api/market-days/notes", p.note, http.StatusCreated)
	g.Get("/api/market-days/causes", p.causes)
	g.Get("/api/market-days/causes/{cause}", p.cause)
	g.Get("/api/market-days/days/{day}", p.day)
	g.Get("/api/market-days/days/{day}/alike", p.alike)
}

func (p Pages) there() error {
	if p.Service == nil {
		return web.Refuse(http.StatusServiceUnavailable, "The market days are not available")
	}
	return nil
}

// answered gives a file that cannot be read the answer Python gives it.
func answered(found *pyjson.Object, err error) (any, error) {
	if IsUnreadable(err) {
		return nil, web.Refuse(http.StatusServiceUnavailable,
			"A file of the market days cannot be read, and is left as it is: "+err.Error())
	}
	if err != nil {
		return nil, err
	}
	return found, nil
}

func unprocessable(said string) error { return web.Refuse(http.StatusUnprocessableEntity, said) }

func none(values []string, pattern *regexp.Regexp, most int) bool {
	return len(values) <= most && !slices.ContainsFunc(values, func(v string) bool { return !pattern.MatchString(v) })
}

func list(values *[]string) []string {
	if values == nil {
		return nil
	}
	return *values
}

func value[T any](p *T) T {
	var zero T
	if p != nil {
		return *p
	}
	return zero
}

func configurations(asked *[]string) ([]string, error) {
	if !none(list(asked), configurationName, 12) {
		return nil, unprocessable("configurations are backtest configurations' ids, twelve at most")
	}
	return list(asked), nil
}

type overviewIn struct {
	From           *pytime.Date `query:"from"`
	To             *pytime.Date `query:"to"`
	Asset          *string      `query:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
	Window         *string      `query:"window" pattern:"^[a-z0-9_]{1,24}$"`
	By             string       `query:"by" pattern:"^(shape|size|gap|before|early_size|early_shape|release|release_kind)$" default:"shape"`
	Configurations *[]string    `query:"configurations"`
	Shapes         *[]string    `query:"shapes"`
	Sizes          *[]string    `query:"sizes"`
	Real           bool         `query:"real" default:"true"`
	Releases       string       `query:"releases" pattern:"^(all|with|without)$" default:"all"`
	Kinds          *[]string    `query:"kinds"`
}

func (p Pages) overview(r *http.Request, in *overviewIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	if !none(list(in.Shapes), typeName, 8) || !none(list(in.Sizes), typeName, 8) {
		return nil, unprocessable("shapes and sizes are names of types")
	}
	if !none(list(in.Kinds), releaseName, 12) {
		return nil, unprocessable("kinds are the calendar's names of releases")
	}
	chosen, err := configurations(in.Configurations)
	if err != nil {
		return nil, err
	}
	found, err := p.Service.Overview(r.Context(), Asked{
		First: in.From, Last: in.To, Asset: value(in.Asset), Window: value(in.Window), By: in.By, Releases: in.Releases,
		Configurations: chosen, Shapes: list(in.Shapes), Sizes: list(in.Sizes), ReleaseKinds: list(in.Kinds),
		WithoutRules: !in.Real,
	})
	if err != nil {
		return answered(nil, err)
	}
	noted, err := p.Service.Noted()
	return answered(found.Set("noted", noted), err)
}

type todayIn struct {
	Asset *string `query:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
}

func (p Pages) today(r *http.Request, in *todayIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	return answered(p.Service.Today(r.Context(), value(in.Asset)))
}

type nothing struct{}

func (p Pages) settings(r *http.Request, _ *nothing) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	return answered(p.Service.Settings(r.Context()))
}

type saveIn struct {
	Body *pyjson.Object `body:"json"`
}

func (p Pages) save(r *http.Request, in *saveIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	found, err := p.Service.SaveSettings(r.Context(), in.Body)
	if err == nil {
		p.Service.Wake()
	}
	return answered(found, err)
}

type calibrationIn struct {
	Asset  *string `query:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
	Window *string `query:"window" pattern:"^[a-z0-9_]{1,24}$"`
}

func (p Pages) calibration(r *http.Request, in *calibrationIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	return answered(p.Service.Calibration(r.Context(), value(in.Asset), value(in.Window)))
}

type recomputeIn struct {
	Body *pyjson.Object `body:"json" default:"{}"`
}

func (p Pages) recompute(_ *http.Request, in *recomputeIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	var asset string
	if given := in.Body.Get("asset"); given != nil {
		name, is := given.(string)
		if !is || !assetName.MatchString(name) {
			return nil, unprocessable("asset is an index, provider/key")
		}
		asset = name
	}
	days := map[string]*pytime.Date{}
	for _, name := range []string{"from", "to"} {
		given := in.Body.Get(name)
		if !pyjson.Truthy(given) {
			continue
		}
		text, is := given.(string)
		day, err := pytime.ParseDate(text)
		if !is || err != nil {
			return nil, unprocessable(name + " is a day, YYYY-MM-DD")
		}
		days[name] = &day
	}
	return answered(p.Service.Recompute(asset, days["from"], days["to"]))
}

type notesIn struct {
	From   *pytime.Date `query:"from"`
	To     *pytime.Date `query:"to"`
	Cause  *string      `query:"cause" pattern:"^[a-z_]{1,24}$"`
	Offset int64        `query:"offset" ge:"0" default:"0"`
	Limit  int64        `query:"limit" ge:"1" le:"100" default:"100"`
}

func (p Pages) notes(_ *http.Request, in *notesIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	return answered(p.Service.DayNotes(daynotes.Query{
		First: in.From, Last: in.To, Cause: in.Cause, Offset: int(in.Offset), Limit: int(in.Limit),
	}))
}

type noteIn struct {
	Body struct {
		Day     pytime.Date `json:"day"`
		Asset   *string     `json:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
		Window  *string     `json:"window" pattern:"^[a-z0-9_]{1,24}$"`
		Causes  []string    `json:"causes" min_length:"1" max_length:"5"`
		Text    string      `json:"text" min_length:"1" max_length:"2000"`
		About   *string     `json:"about" pattern:"^(rule|configuration|script):[0-9a-f]{12}$"`
		Answers *string     `json:"answers" pattern:"^n[0-9a-f]{8}$"`
	} `body:"json"`
}

// note writes what the operator says of a day.
func (p Pages) note(r *http.Request, in *noteIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	said := &in.Body
	return answered(p.Service.AddNote(r.Context(), NoteAsked{Asset: value(said.Asset), Note: daynotes.Note{
		Operator: true, Day: said.Day, Window: value(said.Window), Causes: said.Causes, Text: said.Text,
		About: value(said.About), Answers: value(said.Answers),
	}}))
}

type causesIn struct {
	Strategy *string      `query:"strategy" pattern:"^(rule|configuration|script):[0-9a-f]{12}$"`
	From     *pytime.Date `query:"from"`
	To       *pytime.Date `query:"to"`
	Asset    *string      `query:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
}

func (in *causesIn) asked() CausesAsked {
	return CausesAsked{Strategy: value(in.Strategy), Asset: value(in.Asset), First: in.From, Last: in.To}
}

func (p Pages) causes(r *http.Request, in *causesIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	return answered(p.Service.Causes(r.Context(), in.asked()))
}

type causeIn struct {
	causesIn
	Cause string `path:"cause"`
}

func (p Pages) cause(r *http.Request, in *causeIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	return answered(p.Service.Cause(r.Context(), in.asked(), in.Cause))
}

type dayIn struct {
	Day            pytime.Date `path:"day"`
	Asset          *string     `query:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
	Configurations *[]string   `query:"configurations"`
	Every          bool        `query:"every" default:"false"`
	Real           bool        `query:"real" default:"true"`
}

func (p Pages) day(r *http.Request, in *dayIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	chosen, err := configurations(in.Configurations)
	if err != nil {
		return nil, err
	}
	return answered(p.Service.Day(r.Context(), DayAsked{
		Day: in.Day, Asset: value(in.Asset), Configurations: chosen, Every: in.Every, WithoutRules: !in.Real,
	}))
}

type alikeIn struct {
	Day            pytime.Date `path:"day"`
	Asset          *string     `query:"asset" pattern:"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"`
	Window         *string     `query:"window" pattern:"^[a-z0-9_]{1,24}$"`
	Configurations *[]string   `query:"configurations"`
	Real           bool        `query:"real" default:"true"`
}

func (p Pages) alike(r *http.Request, in *alikeIn) (any, error) {
	if err := p.there(); err != nil {
		return nil, err
	}
	chosen, err := configurations(in.Configurations)
	if err != nil {
		return nil, err
	}
	return answered(p.Service.Alike(r.Context(), AlikeAsked{
		Day: in.Day, Asset: value(in.Asset), Window: value(in.Window), Configurations: chosen, WithoutRules: !in.Real,
	}))
}

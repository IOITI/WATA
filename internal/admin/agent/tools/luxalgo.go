package tools

import (
	"context"
	"slices"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const luxalgoLine = 300

// What luxalgo_view passes on to chart_view as they are.
var viewArguments = []string{"day", "run_id", "asset", "bars", "side", "inputs", "alerts", "start", "end", "rows",
	"plots", "picture"}

// wentWrong is what LuxAlgo, out of reach or refusing, is said with: words the agent can work around.
func wentWrong(name string, err error) *loop.Answer {
	text := pytext.Head(err.Error(), 1000)
	if text == "" {
		text = name + " failed"
	}
	return refused(text)
}

// fittedAnswer is what the admin read of LuxAlgo, or of itself, held to the size of an answer.
func fittedAnswer(name string, value any) (*loop.Answer, error) {
	text, err := dumps(value)
	if err != nil {
		return nil, err
	}
	text, tooLong, err := fitted(name, text, nil)
	switch {
	case err != nil:
		return nil, err
	case tooLong:
		return refused(text), nil
	}
	return said(text), nil
}

func (s *Session) luxalgo(ctx context.Context, name string, arguments *pyjson.Object) (*loop.Answer, error) {
	luxalgo := s.tools.config.LuxAlgo
	switch name {
	case luxalgoTools:
		listed, err := luxalgo.Tools(ctx)
		if err != nil {
			return wentWrong(name, err), nil
		}
		return catalogue(listed, arguments)
	case luxalgoCall:
		tool := arguments.Text("tool")
		asked := arguments.In("arguments")
		if asked == nil {
			asked = &pyjson.Object{}
		}
		text, err := luxalgo.Call(ctx, tool, asked)
		if err != nil {
			return wentWrong(name, err), nil
		}
		if length := pytext.Len(text); length > AnswerChars {
			cut := "ask for less (a page, a limit)"
			if tool == "library_get_source_code" {
				cut = "an indicator's source: bring it in whole with luxalgo_save_script"
			}
			text = pytext.Head(text, AnswerChars-300) + "\n[LuxAlgo's answer was cut at " + grouped(AnswerChars-300) +
				" of its " + grouped(length) + " characters: " + cut + "]"
		}
		return said(text), nil
	case luxalgoKnown:
		slugs := []string{}
		for _, one := range arguments.List("slugs") {
			if slug := pytext.Str(one); !slices.Contains(slugs, slug) {
				slugs = append(slugs, slug)
			}
		}
		known, err := luxalgo.Known(ctx, slugs)
		if err != nil {
			return wentWrong(name, err), nil
		}
		return fittedAnswer(name, known)
	}
	found, err := luxalgo.Source(ctx, arguments.Text("slug"))
	if err != nil {
		return wentWrong(name, err), nil
	}
	if name == luxalgoView {
		return s.view(ctx, found, arguments)
	}
	return s.save(ctx, found, arguments)
}

// catalogue is LuxAlgo's tools as the agent reads them: one whole, or each with the first line of its description.
func catalogue(listed, arguments *pyjson.Object) (*loop.Answer, error) {
	if tool := arguments.Text("tool"); tool != "" {
		entry := listed.In(tool)
		if entry == nil {
			return refused(tool + " is not one of the LuxAlgo tools WATA calls: luxalgo_tools lists them"), nil
		}
		whole := pyjson.Obj("name", tool)
		for key, value := range entry.All() {
			whole.Set(key, value)
		}
		return fittedAnswer(luxalgoTools, whole)
	}
	group := arguments.Get("group")
	found := []any{}
	for tool := range listed.Keys() {
		entry := listed.In(tool)
		if group != nil && !pyjson.Equal(group, entry.Get("group")) {
			continue
		}
		first := ""
		if lines := pytext.SplitLines(entry.Text("description")); len(lines) > 0 {
			first = pytext.Head(lines[0], luxalgoLine)
		}
		found = append(found, pyjson.Obj("name", tool, "group", entry.Get("group"), "line", first))
	}
	return fittedAnswer(luxalgoTools, pyjson.Obj("tools", found))
}

// study calls one of the endpoint's studies of a script LuxAlgo gave, one at a time with the others.
func (s *Session) study(ctx context.Context, name string, arguments *pyjson.Object) (*loop.Answer, error) {
	s.tools.study.Lock()
	defer s.tools.study.Unlock()
	return s.endpoint(ctx, name, arguments)
}

// save brings an indicator in whole as one of the agent's scripts, its origin kept beside it.
func (s *Session) save(ctx context.Context, found, arguments *pyjson.Object) (*loop.Answer, error) {
	name := arguments.Text("name")
	if name == "" {
		name = pytext.Head(found.Text("name"), 69) + " (LuxAlgo)"
	}
	owner := ""
	if pyjson.Truthy(found.Get("owner")) {
		owner = ", © " + pytext.Str(found.Get("owner"))
	}
	page := "https://www.luxalgo.com/library/indicator/" + pytext.Str(found.Get("slug")) + "/"
	description := pytext.Head("LuxAlgo's "+pytext.Str(found.Get("name"))+", from its Library ("+page+"): "+
		pytext.Str(found.Get("licence"))+owner+".", 500)
	saved, err := s.study(ctx, "pine_save",
		pyjson.Obj("source", found.Get("source"), "name", name, "description", description))
	if err != nil || saved.IsError {
		return saved, err
	}
	answer, _ := parsed(saved.Text).(*pyjson.Object)
	if answer == nil || !pyjson.Truthy(answer.Get("saved")) {
		return saved, nil
	}
	// Saved all the same where its origin cannot be kept: its header still says LuxAlgo.
	origin := pyjson.Obj("provider", "luxalgo", "derived", true, "licence", found.Get("licence"))
	if answer.Has("id") {
		if kept, err := s.tools.config.LuxAlgo.Keep(ctx, pytext.Str(answer.Get("id")), found, s.caller); err == nil {
			origin = kept
		}
	}
	saved.Text, err = dumps(answer.Clone().Set("origin", origin))
	return saved, err
}

// view runs an indicator's whole source on a day by the endpoint's chart_view, as a source not saved.
func (s *Session) view(ctx context.Context, found, arguments *pyjson.Object) (*loop.Answer, error) {
	asked := &pyjson.Object{}
	for _, key := range viewArguments {
		if arguments.Has(key) {
			asked.Set(key, arguments.Get(key))
		}
	}
	asked.Set("source", found.Get("source")).Set("name", pytext.Head(found.Text("name"), 80))
	viewed, err := s.study(ctx, "chart_view", asked)
	if err != nil || viewed.IsError {
		return viewed, err
	}
	if answer, _ := parsed(viewed.Text).(*pyjson.Object); answer != nil {
		written, err := pyjson.Marshal(answer.Clone().Set("indicator", pyjson.Obj("slug", found.Get("slug"),
			"name", found.Get("name"), "licence", found.Get("licence"))), pyjson.Style{Unicode: true, Compact: true})
		if err != nil {
			return nil, err
		}
		viewed.Text = string(written)
	}
	return viewed, nil
}

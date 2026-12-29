package conversations

// The AI agent's pages: its state, its conversations and their stream, what they proposed, the operator's pause. Off
// unless admin.ai_agent.enabled: its state says so, everything else answers 403. A change of settings is previewed and
// saved here with the Configuration editor, as the Configuration page saves; the rest of the agent never reaches it.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/prompts"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/admin/agent/uploads"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/web"
)

const (
	// What the configuration's journal says of a save made from a proposal.
	agentSave   = "saved from an AI agent's proposal"
	maxReviewed = 100
	// What a browser waits before it asks a conversation's stream again.
	streamRetry = 3 * time.Second
)

// Desk is the operator's, as far as these pages use it.
type Desk interface {
	Address(r *http.Request) string
	Record(r *http.Request, action, detail string)
	MayEdit(r *http.Request) error
	StillSignedIn(r *http.Request) bool
}

// Editor is config.json's, as the Configuration page saves it.
type Editor interface {
	Load() (*pyjson.Object, error)
	Preview(sent *pyjson.Object, live []string) (*pyjson.Object, error)
	Save(sent *pyjson.Object, revision, by, as string) (*editor.Saved, error)
}

// Pages are the routes of the AI agent.
type Pages struct {
	Agent *Agent // nil while it is off
	Model string // the settings', which the state says while it is off
	Desk  Desk
	// TelegramSet says whether a Telegram bot is set: whether "Tell me on Telegram" can be said.
	TelegramSet func(ctx context.Context) (set, known bool)
	Teller      *teller.Teller // nil without one
	Scripts     *pine.Scripts  // nil without the Technical Analysis pages
	Rules       *pine.Rules
	Editor      Editor
	// Live are the indices a signal rule is live on, in their order.
	Live func() []string
	// Testable says which settings of a change a backtest can test; SettingsConfig is the configuration with a
	// proposal's settings in it.
	Testable       func(changes []*pyjson.Object) *pyjson.Object
	SettingsConfig func(proposal, config *pyjson.Object) (*pyjson.Object, error)
}

// Routes puts them behind the operator's doors.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/agent", p.state)
	in.Post("/api/agent/pause", p.pause)
	in.Post("/api/agent/resume", p.resume)
	in.Get("/api/agent/conversations", p.list)
	in.Post("/api/agent/conversations", p.create, http.StatusCreated)
	in.Post("/api/agent/tasks", p.createTask, http.StatusCreated)
	in.Post("/api/agent/files", p.stage, http.StatusCreated)
	in.Delete("/api/agent/files/{file_id}", p.unstage, http.StatusNoContent)
	in.Get("/api/agent/conversations/{conversation_id}/files/{file_id}", p.attachment)
	in.Post("/api/agent/reviews/config", p.reviewConfig, http.StatusCreated)
	in.Post("/api/agent/reviews/rule", p.reviewRule, http.StatusCreated)
	in.Post("/api/agent/reviews/script", p.reviewScript, http.StatusCreated)
	in.Post("/api/agent/conversations/{conversation_id}/task/answer", p.answer)
	in.Post("/api/agent/conversations/{conversation_id}/task/stop", p.stopTask)
	in.Post("/api/agent/conversations/{conversation_id}/task/agent", p.hand)
	in.Get("/api/agent/context", p.newContext)
	in.Get("/api/agent/conversations/{conversation_id}/context", p.context)
	in.Get("/api/agent/conversations/{conversation_id}", p.conversation)
	in.Patch("/api/agent/conversations/{conversation_id}", p.rename)
	in.Delete("/api/agent/conversations/{conversation_id}", p.remove, http.StatusNoContent)
	in.Post("/api/agent/conversations/{conversation_id}/requests", p.ask)
	in.Post("/api/agent/conversations/{conversation_id}/stop", p.stop)
	in.Post("/api/agent/conversations/{conversation_id}/retry", p.retry)
	in.Post("/api/agent/conversations/{conversation_id}/feedback", p.feedback, http.StatusNoContent)
	in.Post("/api/agent/conversations/{conversation_id}/proposals/{proposal_id}/apply", p.apply)
	doors.Editing.Post("/api/agent/conversations/{conversation_id}/proposals/{proposal_id}/preview", p.preview)
	in.Post("/api/agent/conversations/{conversation_id}/proposals/{proposal_id}/dismiss", p.dismiss)
	in.Get("/api/agent/conversations/{conversation_id}/stream", p.stream)
	in.Get("/api/agent/verdicts", p.verdicts)
	in.Get("/api/agent/artefacts", p.artefacts)
}

func (p *Pages) agent() (*Agent, error) {
	if p.Agent == nil {
		return nil, web.Refuse(http.StatusForbidden, "The AI agent is off: switch it on in Configuration › AI agent")
	}
	return p.Agent, nil
}

// answered gives what was made, a refusal of the scripts or the rules said with its status.
func answered[T any](made T, err error) (any, error) {
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return made, nil
}

type byConversation struct {
	ID string `path:"conversation_id"`
}

func (p *Pages) state(r *http.Request, _ *struct{}) (any, error) {
	if p.Agent == nil {
		return pyjson.Obj("enabled", false, "model", p.Model), nil
	}
	said, err := p.Agent.State()
	if err != nil {
		return nil, err
	}
	said.Set("key", p.Agent.HasKey(r.Context()))
	var telegram any
	if p.TelegramSet != nil {
		if set, known := p.TelegramSet(r.Context()); known {
			telegram = set
		}
	}
	return said.Set("telegram", telegram), nil
}

func (p *Pages) paused(r *http.Request, paused bool) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	pause, err := agent.SetPause(paused, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	var said any
	if pause != nil {
		said = pause
	}
	return pyjson.Obj("pause", said), nil
}

func (p *Pages) pause(r *http.Request, _ *struct{}) (any, error)  { return p.paused(r, true) }
func (p *Pages) resume(r *http.Request, _ *struct{}) (any, error) { return p.paused(r, false) }

func (p *Pages) list(_ *http.Request, in *struct {
	Subject *string `query:"subject" max_length:"80"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	subject := ""
	if in.Subject != nil {
		subject = *in.Subject
	}
	items, err := agent.List(subject)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("items", anys(items)), nil
}

type subjectAsked struct {
	Kind    string  `json:"kind" max_length:"8"`
	ID      string  `json:"id" max_length:"121"`
	Version *int64  `json:"version"`
	Day     *string `json:"day" max_length:"10"`
	At      *string `json:"at" max_length:"16"`
}

func (s *subjectAsked) object() *pyjson.Object {
	if s == nil {
		return nil
	}
	return pyjson.Obj("kind", s.Kind, "id", s.ID, "version", pyjson.OrNull(s.Version), "day", pyjson.OrNull(s.Day),
		"at", pyjson.OrNull(s.At))
}

func subjects(asked *[]subjectAsked) []*pyjson.Object {
	if asked == nil {
		return nil
	}
	var made []*pyjson.Object
	for _, one := range *asked {
		made = append(made, one.object())
	}
	return made
}

type askAsked struct {
	Prompt string          `json:"prompt" max_length:"8000"`
	Model  *string         `json:"model" max_length:"40"`
	Effort *string         `json:"effort" max_length:"10"`
	Tell   bool            `json:"tell" default:"false"`
	Attach *[]subjectAsked `json:"attach" max_length:"5"`
}

func text(given *string) string {
	if given == nil {
		return ""
	}
	return *given
}

// told has what becomes of the request just asked (or of the task) said on Telegram once it ends.
func (p *Pages) told(meta *pyjson.Object, kind string, tell bool) (any, error) {
	if !tell || p.Teller == nil {
		return meta, nil
	}
	note := teller.Note{Conversation: meta.Text("id"), Kind: kind}
	if kind == teller.Answer {
		number, _ := pyjson.Whole(meta.Get("request"))
		request := int(number)
		note.Request = &request
	}
	if _, err := p.Teller.Add(note); err != nil {
		return nil, err
	}
	return meta, nil
}

func (p *Pages) create(r *http.Request, in *struct {
	Body struct {
		askAsked
		Subject *subjectAsked `json:"subject"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	body := in.Body
	meta, err := agent.Create(r.Context(), Ask{
		Subject: body.Subject.object(), Prompt: body.askAsked.Prompt, By: p.Desk.Address(r), Model: text(body.Model),
		Effort: text(body.Effort), Attach: subjects(body.Attach),
	})
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return p.told(meta, teller.Answer, body.Tell)
}

type budgetAsked struct {
	USD       float64 `json:"usd"`
	Backtests int64   `json:"backtests"`
	Hours     float64 `json:"hours"`
}

func (p *Pages) createTask(r *http.Request, in *struct {
	Body struct {
		Goal    string          `json:"goal" max_length:"8000"`
		Subject *subjectAsked   `json:"subject"`
		Attach  *[]subjectAsked `json:"attach" max_length:"5"`
		Budget  budgetAsked     `json:"budget"`
		Model   *string         `json:"model" max_length:"40"`
		Effort  *string         `json:"effort" max_length:"10"`
		Tell    bool            `json:"tell" default:"false"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	body := in.Body
	meta, err := agent.CreateTask(r.Context(), Task{
		Goal: body.Goal, By: p.Desk.Address(r), Subject: body.Subject.object(),
		Budget: pyjson.Obj("usd", body.Budget.USD, "backtests", body.Budget.Backtests, "hours", body.Budget.Hours),
		Model:  text(body.Model), Effort: text(body.Effort), Attach: subjects(body.Attach),
	})
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return p.told(meta, teller.Task, body.Tell)
}

// ── files of the operator's computer, attached to a request ──

func (p *Pages) stage(r *http.Request, in *struct {
	File *multipart.FileHeader `form:"file"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	tooLarge := web.Refuse(http.StatusRequestEntityTooLarge,
		"A file is "+strconv.Itoa(uploads.Largest/(1024*1024))+" MB at most")
	if r.ContentLength > uploads.Largest+64*1024 {
		return nil, tooLarge
	}
	file, err := in.File.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, uploads.Largest+1))
	if err != nil {
		return nil, err
	}
	if len(data) > uploads.Largest {
		return nil, tooLarge
	}
	name := in.File.Filename
	if name == "" {
		name = "file"
	}
	return answered(agent.Uploads.Stage(name, data))
}

func (p *Pages) unstage(_ *http.Request, in *struct {
	ID string `path:"file_id"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	err = agent.Uploads.Remove(in.ID)
	if errors.Is(err, uploads.ErrUnknown) {
		return nil, web.Refuse(http.StatusNotFound, "No such file waiting to be sent")
	}
	return nil, err
}

func (p *Pages) attachment(_ *http.Request, in *struct {
	ID   string `path:"conversation_id"`
	File string `path:"file_id"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	entry, data, err := agent.Attachment(in.ID, in.File)
	if errors.Is(err, uploads.ErrUnknown) {
		return nil, web.Refuse(http.StatusNotFound, "No such file in this conversation")
	}
	if err != nil {
		return nil, err
	}
	media, disposition := entry.Text("media_type"), "attachment"
	if entry.Get("type") == uploads.Text {
		media = "text/plain; charset=utf-8"
	}
	if entry.Get("type") == uploads.Image {
		disposition = "inline"
	}
	return &web.Content{Type: media, Body: data, Headers: map[string]string{
		"Content-Disposition":    disposition + "; filename*=UTF-8''" + pytext.Quote(entry.Text("name")),
		"X-Content-Type-Options": "nosniff", "Cache-Control": "private, max-age=3600",
	}}, nil
}

// ── a change reviewed before it is saved: nothing is saved here ──

type reviewAsked struct {
	Prompt *string `json:"prompt" max_length:"8000"`
	Model  *string `json:"model" max_length:"40"`
	Effort *string `json:"effort" max_length:"10"`
	Tell   bool    `json:"tell" default:"false"`
}

func (p *Pages) reviewed(r *http.Request, agent *Agent, body reviewAsked, subject *pyjson.Object, prompt string,
	files ...File,
) (any, error) {
	if said := text(body.Prompt); said != "" {
		prompt = said
	}
	meta, err := agent.Create(r.Context(), Ask{
		Subject: subject, Prompt: prompt, By: p.Desk.Address(r), Model: text(body.Model), Effort: text(body.Effort),
		Files: files,
	})
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return p.told(meta, teller.Answer, body.Tell)
}

func reviewNumber() string {
	var random [4]byte
	_, _ = rand.Read(random[:]) // never fails
	return hex.EncodeToString(random[:])
}

func (p *Pages) live() []string {
	if p.Live == nil {
		return nil
	}
	return p.Live()
}

func (p *Pages) reviewConfig(r *http.Request, in *struct {
	Body struct {
		reviewAsked
		Config *pyjson.Object `json:"config"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	preview, err := p.Editor.Preview(in.Body.Config, p.live())
	if err != nil {
		return nil, err
	}
	changes := preview.List("changes")
	if len(changes) == 0 {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "Nothing changed: there is nothing to review")
	}
	plural := "s"
	if len(changes) == 1 {
		plural = ""
	}
	subject := pyjson.Obj("kind", kindChange, "id", reviewNumber(),
		"label", fmt.Sprintf("a change of config.json, %d key%s", len(changes), plural),
		"change", pyjson.Obj("of", "config", "changes", changes[:min(len(changes), maxReviewed)],
			"services", preview.In("impact").Get("services"), "warnings", preview.Get("warnings"),
			"testable", p.Testable(preview.Objects("changes"))))
	return p.reviewed(r, agent, in.Body.reviewAsked, subject, prompts.ConfigReview())
}

// The parts of a rule a review says the change of.
var ruleParts = []string{"name", "asset", "side", "bars", "script", "inputs", "alerts", "alert_calls", "indice",
	"history_days"}

// rulePart is a rule's part as a save compares it: its script by id and version, an input by id and value, nothing
// empty.
func rulePart(rule *pyjson.Object, part string) any {
	value := rule.Get(part)
	each := func(first, second string) any {
		made := []any{}
		for _, entry := range rule.Objects(part) {
			made = append(made, pyjson.Obj(first, entry.Get(first), second, entry.Get(second)))
		}
		return made
	}
	object, is := value.(*pyjson.Object)
	switch {
	case part == "script" && is:
		return pyjson.Obj("id", object.Get("id"), "version", object.Get("version"))
	case part == "inputs":
		return each("id", "value")
	case part == "alerts":
		return each("title", "action")
	case is:
		kept := &pyjson.Object{}
		for key, item := range object.All() {
			if item != nil {
				kept.Set(key, item)
			}
		}
		return kept
	}
	return value
}

func (p *Pages) reviewRule(r *http.Request, in *struct {
	Body struct {
		reviewAsked
		RuleID *string                `json:"rule_id" max_length:"64"`
		Fields signalrules.RuleFields `json:"fields"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	loaded, err := p.Rules.Load()
	if err != nil {
		return nil, indicators.Refused(err)
	}
	var before *pyjson.Object
	if id := text(in.Body.RuleID); id != "" {
		rule, err := loaded.Find(id)
		if err != nil {
			return nil, indicators.Refused(err)
		}
		before = rule.Kept
	}
	after := in.Body.Fields.Object()
	version, _ := pyjson.Whole(after.In("script").Get("version"))
	if _, _, err := p.Rules.Pin(after.In("script").Text("id"), int(version)); err != nil {
		return nil, indicators.Refused(err)
	}
	sorted := func(rule *pyjson.Object, part string) string {
		return dumped(rulePart(rule, part), pyjson.Style{SortKeys: true})
	}
	changes := []any{}
	for _, part := range ruleParts {
		if before == nil || sorted(before, part) != sorted(after, part) {
			changes = append(changes, pyjson.Obj("part", part, "before", rulePart(before, part), "after", rulePart(after, part)))
		}
	}
	if before != nil && len(changes) == 0 {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "Nothing changed: there is nothing to review")
	}
	var rule any
	label := "a new rule, " + pytext.Str(after.Get("name"))
	if before != nil {
		rule = picked(before, "id", "name", "mode")
		label = "a change of the rule " + pytext.Str(before.Get("name"))
	}
	subject := pyjson.Obj("kind", kindChange, "id", reviewNumber(), "label", label,
		"change", pyjson.Obj("of", "rule", "rule", rule, "changes", changes, "after", after))
	return p.reviewed(r, agent, in.Body.reviewAsked, subject, prompts.RuleReview())
}

func (p *Pages) reviewScript(r *http.Request, in *struct {
	Body struct {
		reviewAsked
		ScriptID    string `json:"script_id" max_length:"64"`
		BaseVersion int64  `json:"base_version" ge:"1"`
		Source      string `json:"source" max_length:"262144"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	script, err := p.Scripts.Script(in.Body.ScriptID)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	subject := pyjson.Obj("kind", kindDraft, "id", reviewNumber(), "label", "a draft of "+script.Name,
		"script_id", script.ID, "base_version", in.Body.BaseVersion)
	return p.reviewed(r, agent, in.Body.reviewAsked, subject, prompts.DraftReview(),
		File{Name: store.Draft, Text: in.Body.Source})
}

// ── its tasks, its conversations ──

func (p *Pages) answer(r *http.Request, in *struct {
	ID   string `path:"conversation_id"`
	Body struct {
		Answer string `json:"answer" max_length:"4000"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.AnswerQuestion(in.ID, in.Body.Answer, p.Desk.Address(r)))
}

func (p *Pages) stopTask(r *http.Request, in *byConversation) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.StopTask(in.ID, p.Desk.Address(r)))
}

func (p *Pages) hand(r *http.Request, in *struct {
	ID   string `path:"conversation_id"`
	Body struct {
		USD    float64 `json:"usd"`
		Model  *string `json:"model" max_length:"40"`
		Effort *string `json:"effort" max_length:"10"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.HandToAgent(r.Context(), in.ID, in.Body.USD, p.Desk.Address(r), text(in.Body.Model),
		text(in.Body.Effort)))
}

func (p *Pages) newContext(r *http.Request, in *struct {
	Model *string `query:"model" max_length:"40"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Context(r.Context(), "", in.Model))
}

func (p *Pages) context(r *http.Request, in *struct {
	ID    string  `path:"conversation_id"`
	Model *string `query:"model" max_length:"40"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Context(r.Context(), in.ID, in.Model))
}

func (p *Pages) conversation(r *http.Request, in *byConversation) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Conversation(r.Context(), in.ID))
}

func (p *Pages) rename(_ *http.Request, in *struct {
	ID   string `path:"conversation_id"`
	Body struct {
		Title string `json:"title" max_length:"200"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Rename(in.ID, in.Body.Title))
}

func (p *Pages) remove(_ *http.Request, in *byConversation) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return nil, agent.Remove(in.ID)
}

func (p *Pages) ask(r *http.Request, in *struct {
	ID   string   `path:"conversation_id"`
	Body askAsked `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	body := in.Body
	meta, err := agent.Ask(r.Context(), in.ID, Again{
		Prompt: body.Prompt, By: p.Desk.Address(r), Model: text(body.Model), Effort: text(body.Effort),
		Attach: subjects(body.Attach),
	})
	if err != nil {
		return nil, indicators.Refused(err)
	}
	return p.told(meta, teller.Answer, body.Tell)
}

func (p *Pages) stop(_ *http.Request, in *byConversation) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Stop(in.ID))
}

func (p *Pages) retry(_ *http.Request, in *byConversation) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Retry(in.ID))
}

func (p *Pages) feedback(_ *http.Request, in *struct {
	ID   string `path:"conversation_id"`
	Body struct {
		Request int64   `json:"request"`
		Value   *string `json:"value" oneof:"like dislike"`
	} `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return nil, agent.Feedback(in.ID, int(in.Body.Request), pyjson.OrNull(in.Body.Value))
}

// ── what they proposed ──

type byProposal struct {
	ID       string `path:"conversation_id"`
	Proposal string `path:"proposal_id"`
}

type applyAsked struct {
	// Revision is that of config.json a change of settings was previewed at.
	Revision *string `json:"revision" max_length:"128"`
	// IntoEditor puts a script's change from a draft reviewed in the operator's editor, unsaved, rather than saves it.
	IntoEditor bool `json:"into_editor" default:"false"`
}

func (p *Pages) apply(r *http.Request, in *struct {
	ID       string      `path:"conversation_id"`
	Proposal string      `path:"proposal_id"`
	Body     *applyAsked `body:"json"`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	switch {
	case in.Body != nil && in.Body.IntoEditor:
		return answered(agent.IntoEditor(in.ID, in.Proposal, p.Desk.Address(r)))
	case in.Body == nil || in.Body.Revision == nil:
		return answered(agent.Settle(r.Context(), in.ID, in.Proposal, true, p.Desk.Address(r)))
	}
	return p.saveSettings(r, agent, in.ID, in.Proposal, *in.Body.Revision)
}

// proposedConfig is a change of settings, the configuration with it (as the editor loads it, secrets masked), and its
// revision.
func (p *Pages) proposedConfig(agent *Agent, id, proposal string) (made, config *pyjson.Object, revision any, err error) {
	if made, err = agent.PendingSettings(id, proposal); err != nil {
		return nil, nil, nil, err
	}
	loaded, err := p.Editor.Load()
	if err != nil {
		return nil, nil, nil, err
	}
	config, err = p.SettingsConfig(made, loaded.In("config"))
	return made, config, loaded.Get("revision"), err
}

func (p *Pages) preview(_ *http.Request, in *byProposal) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	_, config, revision, err := p.proposedConfig(agent, in.ID, in.Proposal)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	live := slices.Clone(p.live())
	slices.Sort(live)
	said, err := p.Editor.Preview(config, slices.Compact(live))
	if err != nil {
		return nil, err
	}
	answer := pyjson.Obj("revision", revision)
	for key, value := range said.All() {
		answer.Set(key, value)
	}
	return answer, nil
}

func (p *Pages) saveSettings(r *http.Request, agent *Agent, id, proposal, revision string) (any, error) {
	if err := p.Desk.MayEdit(r); err != nil {
		return nil, err
	}
	made, config, _, err := p.proposedConfig(agent, id, proposal)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	by := p.Desk.Address(r)
	// Refused (409) when the file was saved since the preview: its revision moved on.
	saved, err := p.Editor.Save(config, revision, by, agentSave)
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "configuration saved", "From the AI agent's proposal "+pytext.ReprOf(made.Get("title"))+". "+
		saved.Said()+" Previous version kept as "+saved.Backup+".")
	written := saved.Object()
	settled, err := agent.SettingsSaved(id, proposal, by, written)
	if err != nil {
		return nil, err
	}
	answer := settled.Clone()
	return answer.Set("impact", written.Get("impact")).Set("restart_required", len(saved.Impact.Services) > 0), nil
}

func (p *Pages) dismiss(r *http.Request, in *byProposal) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	return answered(agent.Settle(r.Context(), in.ID, in.Proposal, false, p.Desk.Address(r)))
}

// stream is the events of one conversation: "changed" (read it again), "delta" (a piece of text, at its offset in its
// block) and "writing" (a tool call's input growing). It ends with the session.
func (p *Pages) stream(r *http.Request, in *byConversation) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	events, stop, err := agent.Follow(in.ID)
	if err != nil {
		return nil, err
	}
	return &web.Events[*pyjson.Object]{
		Retry: streamRetry,
		First: web.Event{Kind: "connected", Data: pyjson.Obj()},
		Next:  events,
		Said: func(event *pyjson.Object) web.Event {
			return web.Event{Kind: event.Text("type"), Data: event}
		},
		May:  func() bool { return p.Desk.StillSignedIn(r) },
		Done: stop,
	}, nil
}

func (p *Pages) verdicts(_ *http.Request, in *struct {
	About []string `query:"about" max_length:"200" default:""`
}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	if agent.Verdicts == nil {
		return pyjson.Obj("items", pyjson.Obj()), nil
	}
	var asked []string
	for _, entry := range in.About {
		if pytext.Len(entry) <= 80 {
			asked = append(asked, entry)
		}
	}
	return pyjson.Obj("items", agent.Verdicts.Of(asked)), nil
}

func (p *Pages) artefacts(*http.Request, *struct{}) (any, error) {
	agent, err := p.agent()
	if err != nil {
		return nil, err
	}
	items, err := agent.Artefacts()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("items", anys(items)), nil
}

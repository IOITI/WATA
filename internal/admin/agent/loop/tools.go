package loop

import (
	"context"

	"github.com/IOITI/wata/internal/pyjson"
)

// Tools are what the model may call: the agent's tools.
type Tools interface {
	// Definitions are each tool's {name, description, input_schema}, as the API is sent them.
	Definitions() []*pyjson.Object
	// IsRead says whether a tool only reads: reads run at once, the others in their order.
	IsRead(name string) bool
	// Session opens the tools for one request. task is a research task's, readOnly a review's that only reads.
	Session(ctx context.Context, conversation string, task, readOnly bool) (Session, error)
}

// Session is the tools of one request.
type Session interface {
	// Call runs a tool. A refusal is an answer with IsError; an error is a failure nobody foresaw, said by the name its
	// PythonName() gives when it has one. progress tells what a long call waits for; stopping says whether the operator
	// stopped the request. Reads are called at once, from several goroutines; a write's ctx is never cancelled.
	Call(ctx context.Context, name string, arguments any, request int, progress func(detail string),
		stopping func() bool) (*Answer, error)
	Close() error
}

// Answer is what a tool answered, and what it made, for the request to keep.
type Answer struct {
	Text    string
	IsError bool
	Runs    []string // the backtests it started
	// Proposal and what follows are nil when the call made none.
	Proposal   *pyjson.Object // {id, ...}
	Script     *pyjson.Object // what a saved script is noted with among the artefacts
	Experiment string         // the id of the experiment it opened, or empty
	Rule       *pyjson.Object // what a saved rule is noted with
	TaskDone   *pyjson.Object // a research task's conclusion
	Question   *pyjson.Object // a question of a task to the operator
	Memory     *pyjson.Object // {name, action, ...}
	Chart      *pyjson.Object
	Verdict    *pyjson.Object
	Picture    []byte // a PNG
	// PictureTitle is a text, or nil.
	PictureTitle any
}

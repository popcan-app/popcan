package mcpservices

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/closedlist"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var waitSchema = json.RawMessage(`{"type":"object","properties":{"run":{"type":"string","description":"The run id a tool answered","maxLength":64},"timeoutMs":{"type":"integer","description":"How long to wait at most, a minute by default","minimum":0,"maximum":90000}},"required":["run"],"additionalProperties":false}`)

const (
	waitText    = "Wait for a tool that answered a run id instead of a result. Answers the result, or the status while it still runs or waits for the owner."
	runningNext = "it still runs: call runs_wait with run; do not call the tool again"
	ownerNext   = "the owner is asked; it goes on by itself after the answer: call runs_wait with run later; do not call the tool again"
)

// Door is one program at the address of its service: what it sees of Popcan and all it can call.
type Door struct {
	lists       *closedlist.Service
	c           closedlist.Caller
	title, text string
}

func (d *Door) ID() string    { return d.c.ID }
func (d *Door) Label() string { return d.c.Label }

func (d *Door) About() (title, text string) { return d.title, d.text }

// Tools are the tools as the owner accepted them, also those that wait for the owner now: many programs read the list once.
func (d *Door) Tools() []toolbox.Tool {
	out := make([]toolbox.Tool, 0, len(d.c.Tools)+1)
	for _, t := range d.c.Tools {
		out = append(out, toolbox.Tool{Name: t.Name, Description: t.Description, Schema: t.Input, Mutates: t.Mutates})
	}
	if slices.ContainsFunc(d.c.Tools, func(t closedlist.Tool) bool { return t.Function != "" }) {
		out = append(out, toolbox.Tool{Name: WaitTool, Description: waitText, Schema: waitSchema})
	}
	return out
}

func (d *Door) Call(ctx context.Context, name string, args json.RawMessage) (toolbox.Result, bool) {
	var a closedlist.Answer
	var err error
	if name == WaitTool {
		a, err = d.wait(ctx, args)
	} else {
		a, err = d.lists.Call(ctx, d.c, name, args)
	}
	if err != nil {
		return toolbox.Result{Text: message(err)}, true
	}
	changes := slices.ContainsFunc(d.c.Tools, func(t closedlist.Tool) bool { return t.Mutates && t.Function != "" && t.Function == a.Function })
	return answer(a, changes)
}

func (d *Door) wait(ctx context.Context, args json.RawMessage) (closedlist.Answer, error) {
	in := struct {
		Run       string `json:"run"`
		TimeoutMs *int   `json:"timeoutMs"`
	}{}
	if scripthost.ValidateArgs(waitSchema, args, 1<<10) != nil || json.Unmarshal(args, &in) != nil {
		return closedlist.Answer{}, closedlist.ErrArgs
	}
	wait := time.Minute
	if in.TimeoutMs != nil {
		wait = time.Duration(*in.TimeoutMs) * time.Millisecond
	}
	return d.lists.Wait(ctx, d.c, in.Run, wait)
}

func answer(a closedlist.Answer, changes bool) (toolbox.Result, bool) {
	switch a.Status {
	case runs.StatusDone:
		if len(a.Result) == 0 {
			return toolbox.Result{Text: "null"}, false
		}
		return toolbox.Result{Text: string(a.Result)}, false
	case runs.StatusQueued, runs.StatusRunning, runs.StatusWaiting:
		next := runningNext
		if a.Status == runs.StatusWaiting {
			next = ownerNext
		}
		b, _ := json.Marshal(map[string]string{"run": a.Run, "status": a.Status, "next": next})
		return toolbox.Result{Text: string(b)}, false
	}
	return toolbox.Result{Text: failure(a.Failure, a.Error, changes)}, true
}

// failure says in words what a program can do about a failed run.
func failure(f *skills.Failure, text string, changes bool) string {
	text = errtext.Plain(text)
	switch {
	case text == "" && f == nil:
		return "the tool failed"
	case f == nil:
		return text
	case f.Kind == scripthost.FailReturn:
		return "the answer no longer fits what this tool promises; the site or app behind it may have changed. Calling again does not help until it is repaired"
	case f.Class == skills.ClassTransient:
		where := "what this tool asks"
		if f.Host != "" {
			where = f.Host
		}
		if changes {
			return where + " does not answer now; the change may have been made all the same, so look before you try again"
		}
		return where + " does not answer now; try again in a few minutes"
	case text == "":
		return "the tool failed"
	}
	return text
}

func message(err error) string {
	for _, known := range []error{
		closedlist.ErrUnknownTool, closedlist.ErrArgs, closedlist.ErrTooFast, closedlist.ErrDayFull, closedlist.ErrOwner, closedlist.ErrNoRun, closedlist.ErrBusy, closedlist.ErrStorage,
	} {
		if errors.Is(err, known) {
			return errtext.Of(err)
		}
	}
	return toolbox.Message(err)
}

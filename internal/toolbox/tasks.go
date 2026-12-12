package toolbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/tasks"
)

// TaskNotice tells the owner that a caller other than the owner scheduled, changed or removed a task.
type TaskNotice func(ctx context.Context, c Caller, t tasks.Task, change string)

var ErrExternalSchedule = errors.New("toolbox: an external agent's chats cannot schedule prompts; only the owner's own chats run on an external agent, so schedule an approved skill function instead")

const (
	TaskAdded   = "added"
	TaskChanged = "changed"
	TaskRemoved = "removed"
)

type taskArgs struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Cron    string          `json:"cron"`
	Event   string          `json:"event"`
	Skill   string          `json:"skill"`
	Params  json.RawMessage `json:"params"`
	Prompt  string          `json:"prompt"`
	Device  string          `json:"device"`
	Display int             `json:"display"`
	Enabled *bool           `json:"enabled"`
}

func (a taskArgs) input() (tasks.Input, error) {
	in := tasks.Input{Name: a.Name, Cron: a.Cron, Event: a.Event, Device: a.Device, Display: a.Display, Enabled: a.Enabled == nil || *a.Enabled}
	switch {
	case a.Skill != "" && strings.TrimSpace(a.Prompt) == "":
		in.Kind, in.Ref, in.Params = tasks.KindScript, a.Skill, a.Params
	case a.Skill == "" && strings.TrimSpace(a.Prompt) != "" && len(a.Params) == 0:
		in.Kind, in.Prompt = tasks.KindAgent, a.Prompt
	default:
		return in, ErrArgs
	}
	return in, nil
}

func taskMaker(ctx context.Context, c Caller) tasks.Maker {
	m := tasks.Maker{Key: c.widgetOwner(), Label: c.Label}
	if r, ok := chatref.From(ctx); ok {
		m.Label, m.Connection = cmp.Or(r.Agent, c.Label), r.Connection
	}
	return m
}

// TaskActor names who changes a task: the chat's agent when there is one, else the caller.
func TaskActor(ctx context.Context, c Caller) string { return taskMaker(ctx, c).Label }

func taskPrincipal(c Caller) auth.Principal {
	if c.Kind == "owner" {
		return auth.Principal{Kind: "owner"}
	}
	return auth.Principal{Kind: "token", TokenID: c.ID}
}

func ownTask(c Caller, t tasks.Task) bool {
	switch c.Kind {
	case "owner":
		return true
	case "token":
		return t.TokenID == c.ID && t.Agent == ""
	case "agent":
		return t.Agent == c.widgetOwner()
	}
	return false
}

func taskTools(d Deps) []Tool {
	svc := d.Tasks
	notice := func(ctx context.Context, c Caller, t tasks.Task, change string) {
		if d.TaskNotice != nil && c.Kind != "owner" {
			d.TaskNotice(context.WithoutCancel(ctx), c, t, change)
		}
	}
	mine := func(ctx context.Context, c Caller, id string) (tasks.Task, error) {
		t, err := svc.Get(ctx, id)
		if err != nil {
			return tasks.Task{}, err
		}
		if !ownTask(c, t) {
			return tasks.Task{}, tasks.ErrNotFound
		}
		return t, nil
	}
	return []Tool{
		{
			Name: "tasks_list", Scope: "tasks.write",
			Description: "List the schedules you made: each runs an approved skill function or a prompt for you in a new chat, on a cron schedule or an event, with its next and last run.",
			Schema:      obj(nil),
			Call: func(ctx context.Context, c Caller, _ json.RawMessage) (Result, error) {
				all, err := svc.List(ctx)
				if err != nil {
					return Result{}, err
				}
				out := make([]tasks.Task, 0, len(all))
				for _, t := range all {
					if ownTask(c, t) {
						out = append(out, t)
					}
				}
				return jsonText(out)
			},
		},
		{
			Name: "tasks_schedule", Scope: "tasks.write", Mutates: true,
			Description: "Schedule a run, or change one you made (id). Give exactly one of skill (an approved function, slug#function, never a draft; it runs with the needs approved on main and your scopes) or prompt (you get it in a new chat at that time), and exactly one of cron (five fields in the server's time zone, at most every 15 minutes, e.g. \"0 8 * * *\" daily at 08:00) or event. You keep at most 20 schedules. The owner is told about each one and can change or remove it; the owner approves each prompt first, and a chat with an external agent can schedule only skill functions.",
			Schema: obj(map[string]prop{
				"id":      str("A schedule you made, to change it", 40),
				"name":    str("What the schedule does, one line", 120),
				"cron":    str("Five-field cron expression or @hourly, @daily, @weekly, @monthly", tasks.MaxCronLen),
				"event":   enum("Run on an event instead of a time", tasks.Events...),
				"skill":   str("An approved skill function, slug#function", 120),
				"params":  anyValue("Parameters for the skill function"),
				"prompt":  str("What to do, for yourself in a new chat", tasks.MaxPrompt),
				"device":  device(),
				"display": display(),
				"enabled": {"type": "boolean", "description": "On by default for a new schedule; unchanged when left out with id"},
			}, "name"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				if c.Kind != "owner" && c.Kind != "token" && c.Kind != "agent" {
					return Result{}, ErrDenied
				}
				a, err := decode[taskArgs](args)
				if err != nil {
					return Result{}, err
				}
				in, err := a.input()
				if err != nil {
					return Result{}, err
				}
				if r, ok := chatref.From(ctx); ok && r.External && c.Kind == "agent" && in.Kind == tasks.KindAgent {
					return Result{}, ErrExternalSchedule
				}
				change := TaskAdded
				var t tasks.Task
				switch {
				case a.ID != "":
					change = TaskChanged
					var old tasks.Task
					if old, err = mine(ctx, c, a.ID); err != nil {
						return Result{}, err
					}
					if a.Enabled == nil {
						in.Enabled = old.Enabled
					}
					if c.Kind == "agent" {
						t, err = svc.AgentUpdate(ctx, taskMaker(ctx, c), a.ID, in)
					} else {
						t, err = svc.Update(ctx, taskPrincipal(c), a.ID, in)
					}
				case c.Kind == "agent":
					t, err = svc.AgentCreate(ctx, taskMaker(ctx, c), in)
				default:
					t, err = svc.Create(ctx, taskPrincipal(c), in)
				}
				if err != nil {
					return Result{}, err
				}
				notice(ctx, c, t, change)
				return jsonText(t)
			},
		},
		{
			Name: "tasks_remove", Scope: "tasks.write", Mutates: true,
			Description: "Remove a schedule you made.",
			Schema:      obj(map[string]prop{"id": str("The schedule's id from tasks_list", 40)}, "id"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID string `json:"id"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				t, err := mine(ctx, c, in.ID)
				if err != nil {
					return Result{}, err
				}
				if err := svc.Delete(ctx, t.ID); err != nil {
					return Result{}, err
				}
				notice(ctx, c, t, TaskRemoved)
				return Result{Text: `{"ok":true}`}, nil
			},
		},
	}
}

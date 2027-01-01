package toolbox

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/tasks"
)

// TaskNotice tells the owner that a caller other than the owner scheduled, changed or removed a task.
type TaskNotice func(ctx context.Context, c Caller, t tasks.Task, change string)

const (
	TaskAdded   = "added"
	TaskChanged = "changed"
	TaskRemoved = "removed"
)

const everyHelp = "15m, 30m, hourly, 2h, 6h, daily or weekly; daily and weekly may add around 07:00 (weekly: around mon 07:00) or window service (the owner's service time)"

type taskArgs struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Cron    string          `json:"cron"`
	Every   string          `json:"every"`
	Event   string          `json:"event"`
	Skill   string          `json:"skill"`
	Params  json.RawMessage `json:"params"`
	Prompt  string          `json:"prompt"`
	Profile int             `json:"profile"`
	Display int             `json:"display"`
	Enabled *bool           `json:"enabled"`
	// LeaveOpen left out with an id stays as it is.
	LeaveOpen *bool `json:"leaveOpen"`
}

func (a taskArgs) input() (tasks.Input, error) {
	in := tasks.Input{Name: a.Name, Cron: a.Cron, Every: a.Every, Event: a.Event, Profile: a.Profile, Display: a.Display, Enabled: a.Enabled == nil || *a.Enabled, LeaveOpen: a.LeaveOpen != nil && *a.LeaveOpen}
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
		m.Label, m.Connection, m.Outside = cmp.Or(r.Agent, c.Label), r.Connection, r.Outside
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
			Description: "List the schedules you made: each runs an approved skill function or a prompt for you in a new chat, on a schedule (every or cron) or an event, with its next and last run.",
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
			Description: "Schedule a run, or change one you made (id). Give exactly one of skill (an approved function, slug#function, never a draft; it runs with the needs approved on main and your scopes) or prompt (you get it in a new chat on the same agent at that time; use it only when the refresh needs judgment), and exactly one of every (preferred: a period the server spreads out so runs do not all start at once), cron (five fields in the server's time zone, at most every 15 minutes, only when an exact minute matters) or event. You keep at most 20 schedules. A skill function costs no tokens, so prefer it. The owner is told about each one and can change or remove it. Only they set sendLimits, the limits on the SMS and mail it sends without asking; your changes keep them.",
			Schema: obj(map[string]prop{
				"id":        str("A schedule you made, to change it", 40),
				"name":      str("What the schedule does, one line", 120),
				"cron":      str("Five-field cron expression or @hourly, @daily, @weekly, @monthly", tasks.MaxCronLen),
				"every":     str(everyHelp, 40),
				"event":     enum("Run on an event instead of a time", tasks.Events...),
				"skill":     str("An approved skill function, slug#function", 130),
				"params":    anyValue("Parameters for the skill function"),
				"prompt":    str("What to do, for yourself in a new chat", tasks.MaxPrompt),
				"profile":   profile(),
				"display":   display(),
				"enabled":   {"type": "boolean", "description": "On by default for a new schedule; unchanged when left out with id"},
				"leaveOpen": {"type": "boolean", "description": "Keep the apps this task opens open when it ends. Off by default"},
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
					if a.LeaveOpen == nil {
						in.LeaveOpen = old.LeaveOpen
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

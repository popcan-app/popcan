package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools/terminal"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	maxNamed      = 80
	maxNamedText  = 1000
	maxNamedItems = 5
)

const viaBrowser = "browser"

// StepArgs are the arguments of a tool that the words about its step need.
type StepArgs struct {
	URL     string            `json:"url"`
	URLs    []string          `json:"urls"`
	Method  string            `json:"method"`
	Via     string            `json:"via"`
	Session string            `json:"session"`
	Body    string            `json:"body"`
	Command string            `json:"command"`
	Args    map[string]string `json:"args"`
	Name    string            `json:"name"`
	Prompt  string            `json:"prompt"`
	Skill   string            `json:"skill"`
	Cron    string            `json:"cron"`
	Every   string            `json:"every"`
	Event   string            `json:"event"`
	Source  string            `json:"source"`
	ID      string            `json:"id"`
	Install []string          `json:"install"`
	Package string            `json:"package"`
	Frozen  bool              `json:"frozen"`
	Field   string            `json:"field"`
	Ref     string            `json:"ref"`
	Key     string            `json:"key"`
	Run     string            `json:"run"`

	app func(pkg string) string
	ref func(run string) string
}

// Names look up what the arguments of a tool only name by an id. Each may be missing.
type Names struct {
	App func(pkg string) string
	// Run is the function of a run, or empty for a run that is not there.
	Run func(id string) string
}

func quoted(s string) string { return textcap.Quote(s, maxNamed) }

func quotedAll(l []string, name func(string) string) string {
	out := make([]string, 0, maxNamedItems+1)
	for i, s := range l {
		if i == maxNamedItems {
			out = append(out, fmt.Sprintf("%d more", len(l)-i))
			break
		}
		out = append(out, name(s))
	}
	return strings.Join(out, ", ")
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return quoted(raw)
	}
	return quoted(u.Hostname())
}

// stepWords says what a step of each tool that can wait for the owner does, after "<agent> wants to", and what tells
// it apart from others.
var stepWords = map[string]func(a StepArgs) (does, body string){
	"http_fetch": func(a StepArgs) (string, string) {
		at, with := "Address: "+textcap.Quote(a.URL, maxNamedText), ""
		if a.Via == viaBrowser {
			at, with = at+"\nThe phone's browser asks, and the site sees whoever is signed in there.", " with your sign-in in the phone's browser"
			if a.Session != "" {
				at, with = at+"\nIt uses the separate browser session "+quoted(a.Session)+".", with+", session "+quoted(a.Session)
			}
		}
		if m := strings.ToUpper(a.Method); m != "" && m != "GET" && m != "HEAD" {
			return "send a " + textcap.Line(m, 10) + " request to " + hostOf(a.URL) + with, at + "\nIt can change something there, and carries this text: " + textcap.Quote(a.Body, maxNamedText)
		}
		return "read a page of " + hostOf(a.URL) + with, at
	},
	"assets_save": func(a StepArgs) (string, string) {
		l := a.URLs
		if a.URL != "" {
			l = append([]string{a.URL}, l...)
		}
		if len(l) == 1 {
			return "download a picture from " + hostOf(l[0]), "Address: " + textcap.Quote(l[0], maxNamedText)
		}
		hosts := slices.Clone(l)
		for i := range hosts {
			hosts[i] = hostOf(hosts[i])
		}
		slices.Sort(hosts)
		return fmt.Sprintf("download %d pictures from ", len(l)) + quotedAll(slices.Compact(hosts), func(s string) string { return s }), ""
	},
	"terminal_run": func(a StepArgs) (string, string) {
		e, _ := terminal.Find(a.Command)
		var with []string
		for _, p := range e.Params {
			if v := a.Args[p.Name]; v != "" {
				with = append(with, p.Name+": "+quoted(v))
			}
		}
		return "run a command on the phone: " + quoted(cmp.Or(e.Description, a.Command)), strings.Join(with, "\n")
	},
	"tasks_schedule": func(a StepArgs) (string, string) {
		does, when := "make the schedule ", cmp.Or(a.Every, a.Cron, a.Event)
		if a.ID != "" {
			does = "change a schedule of its own to "
		}
		what := "It gives itself this task: " + textcap.Quote(a.Prompt, maxNamedText)
		if a.Skill != "" {
			what = "It runs the function " + quoted(a.Skill)
		}
		return does + quoted(a.Name), "When: " + quoted(when) + "\n" + what
	},
	"store_install": func(a StepArgs) (string, string) {
		return "install the app " + a.app(a.ID) + " from " + quoted(a.Source), "App: " + quoted(a.ID)
	},
	"store_updates": func(a StepArgs) (string, string) {
		if len(a.Install) == 1 {
			return "update the app " + a.app(a.Install[0]), "App: " + quoted(a.Install[0])
		}
		return fmt.Sprintf("update %d apps", len(a.Install)), "Apps: " + quotedAll(a.Install, a.app)
	},
	"device_freeze_app": func(a StepArgs) (string, string) {
		if a.Frozen {
			return "freeze the app " + a.app(a.Package), "App: " + quoted(a.Package) + "\nIt does not run or notify until it is unfrozen."
		}
		return "unfreeze the app " + a.app(a.Package), "App: " + quoted(a.Package)
	},
	"device_fill_secret": func(a StepArgs) (string, string) {
		return "type " + quoted(a.Field) + " of a sign-in you gave it into the app on the screen", ""
	},
	"skills_call": func(a StepArgs) (string, string) { return "run the function " + quoted(a.Ref), "" },
	"runs_resume": func(a StepArgs) (string, string) {
		if ref := a.ref(a.Run); ref != "" {
			return "go on with a failed run of the function " + quoted(ref), "Run: " + quoted(a.Run)
		}
		return "go on with a failed run", "Popcan does not know this run: " + quoted(a.Run)
	},
	"device_key": func(a StepArgs) (string, string) {
		return "press the key " + quoted(a.Key), "It may send what is typed on the screen."
	},
	"device_tap":   func(StepArgs) (string, string) { return "touch the screen", "" },
	"device_swipe": func(StepArgs) (string, string) { return "swipe on the screen", "" },
	"device_act":   func(StepArgs) (string, string) { return "press something on the screen", "" },
}

// StepWords are the words of a step for the owner, or false for a tool that has none.
func StepWords(t toolbox.Tool, args json.RawMessage, names Names) (does, body string, ok bool) {
	if t.Group == toolbox.GroupExternal {
		server, tool, _ := strings.Cut(strings.TrimPrefix(t.Name, toolbox.ExternalPrefix), "__")
		return "use " + quoted(tool) + " of your MCP server " + quoted(server), "", true
	}
	words, ok := stepWords[t.Name]
	if !ok {
		return "use " + t.Name, "", false
	}
	a := StepArgs{app: func(pkg string) string {
		if names.App != nil {
			return quoted(cmp.Or(names.App(pkg), pkg))
		}
		return quoted(pkg)
	}, ref: func(run string) string {
		if names.Run == nil {
			return ""
		}
		return names.Run(run)
	}}
	if json.Unmarshal(args, &a) != nil {
		return "use " + t.Name, "", true
	}
	does, body = words(a)
	return does, body, true
}

// MayWait says whether a step can wait for the owner, in any kind of chat.
func MayWait(t toolbox.Tool, c toolbox.Caller, args json.RawMessage) bool {
	_, assist := AssistRisky(t.Name, args, "send", "")
	return assist || Risky(t, c, args) || outlives(t.Name, args)
}

func (s *Service) words(ctx context.Context, t toolbox.Tool, args json.RawMessage) (does, body string) {
	var names Names
	if s.d.AppName != nil {
		names.App = func(pkg string) string { return s.d.AppName(ctx, pkg) }
	}
	if s.d.RunRef != nil {
		names.Run = func(id string) string { return s.d.RunRef(ctx, id) }
	}
	does, body, _ = StepWords(t, args, names)
	return does, body
}

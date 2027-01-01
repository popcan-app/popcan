package workspace

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/textcap"
)

var ErrTask = errors.New("workspace: TASK.md")

const (
	MaxTaskBytes  = 32 << 10
	MaxTaskPrompt = 4000
	maxTaskTitle  = 120
	maxTaskHeader = 20
)

// TaskModels are the roles a prompt task may run on; the first is what a task without one gets.
var TaskModels = []string{"agent", "fast"}

// TaskEvents start a task without anything to read.
var TaskEvents = []string{"server-started", "device-started", "apk-installed"}

// PromptTask is a tasks/<slug>/TASK.md: a header between two --- lines and the instruction below it.
type PromptTask struct {
	Title string
	// A task has one of Cron, Every, Event and Hook, or none when it is started by hand.
	Cron    string
	Every   string
	Event   string
	Hook    *hooks.Filter
	Enabled bool
	Model   string
	Profile int
	// LeaveOpen keeps the apps the task opened when it is over.
	LeaveOpen bool
	Prompt    string
}

func taskErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrTask, fmt.Sprintf(format, args...))
}

func unquote(v string) (string, bool) {
	if len(v) > 1 && (v[0] == '"' || v[0] == '\'') {
		if v[len(v)-1] != v[0] || strings.ContainsAny(v[1:len(v)-1], "\"'\\") {
			return "", false
		}
		return v[1 : len(v)-1], true
	}
	return v, !strings.HasPrefix(v, "\"") && !strings.HasPrefix(v, "'")
}

func listOf(v string) []string {
	var out []string
	for x := range strings.SplitSeq(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// joined starts with an empty item where the first one starts with a quote, which would read as a quoted list.
func joined(v []string) string {
	s := strings.Join(v, ", ")
	if strings.HasPrefix(s, "'") {
		s = ", " + s
	}
	return s
}

// ParseTask reads a TASK.md. The header takes title, enabled, model, profile, leave-open and one of cron, every with around or window, event and hook with app, from, words, kind and type, one a line.
func ParseTask(src string) (PromptTask, error) {
	if len(src) > MaxTaskBytes || !utf8.ValidString(src) {
		return PromptTask{}, taskErr("must be UTF-8 text of at most %d bytes", MaxTaskBytes)
	}
	head, body, ok := strings.Cut(strings.TrimPrefix(strings.ReplaceAll(src, "\r\n", "\n"), "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(src, "---") {
		return PromptTask{}, taskErr("must start with a header between two --- lines")
	}
	t := PromptTask{Enabled: true, Prompt: strings.TrimSpace(body)}
	seen := map[string]bool{}
	var f hooks.Filter
	var every, around, window string
	for i, line := range strings.Split(head, "\n") {
		if i >= maxTaskHeader {
			return PromptTask{}, taskErr("the header has over %d lines", maxTaskHeader)
		}
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if key = strings.TrimSpace(key); !ok || seen[key] {
			return PromptTask{}, taskErr("header line %d is not a new key: value", i+1)
		}
		seen[key] = true
		if val, ok = unquote(strings.TrimSpace(val)); !ok {
			return PromptTask{}, taskErr("%s has quotes that do not match", key)
		}
		switch key {
		case "title":
			t.Title = val
		case "cron":
			c, err := schedule.ParseCron(val)
			if err != nil {
				return PromptTask{}, taskErr("cron must have five fields, like 0 9 * * 1; leave it out for a task started by hand")
			}
			t.Cron = c.String()
		case "every":
			every = val
		case "around":
			around = val
		case "window":
			window = val
		case "event":
			if !slices.Contains(TaskEvents, val) {
				return PromptTask{}, taskErr("event is one of %s", strings.Join(TaskEvents, ", "))
			}
			t.Event = val
		case "hook":
			f.On = val
		case "app":
			f.App = val
		case "from":
			f.From = listOf(val)
		case "words":
			f.Words = listOf(val)
		case "kind":
			f.Kind = val
		case "type":
			f.Type = val
		case "profile":
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 || n > 999 {
				return PromptTask{}, taskErr("profile is the number of an Android profile")
			}
			t.Profile = n
		case "enabled":
			if val != "true" && val != "false" {
				return PromptTask{}, taskErr("enabled must be true or false")
			}
			t.Enabled = val == "true"
		case "leave-open":
			if val != "true" && val != "false" {
				return PromptTask{}, taskErr("leave-open must be true or false")
			}
			t.LeaveOpen = val == "true"
		case "model":
			if !slices.Contains(TaskModels, val) {
				return PromptTask{}, taskErr("model is a role: %s", strings.Join(TaskModels, " or "))
			}
			if val != TaskModels[0] {
				t.Model = val
			}
		default:
			return PromptTask{}, taskErr("the header takes title, cron, every, around, window, event, hook, app, from, words, kind, type, enabled, model, profile and leave-open")
		}
	}
	if f.On != "" {
		f, err := f.Valid()
		if err != nil {
			return PromptTask{}, taskErr("%s", strings.TrimPrefix(err.Error(), hooks.ErrFilter.Error()+": "))
		}
		t.Hook = &f
	}
	if every != "" || around != "" || window != "" {
		spec := every
		if around != "" {
			spec += " around " + around
		}
		if window != "" {
			spec += " window " + window
		}
		e, err := schedule.ParseEvery(spec)
		if err != nil || every == "" {
			return PromptTask{}, taskErr("every is one of %s; daily and weekly may add around: HH:MM or window: service", strings.Join(schedule.Periods[1:], ", "))
		}
		if e.Gap() < schedule.MinAgentGap {
			return PromptTask{}, taskErr("a prompt runs at most every 15 minutes")
		}
		t.Every = e.String()
	}
	starts := 0
	for _, on := range []bool{t.Cron != "", t.Every != "", t.Event != "", t.Hook != nil} {
		if on {
			starts++
		}
	}
	switch {
	case t.Title == "" || utf8.RuneCountInString(t.Title) > maxTaskTitle || textcap.Line(t.Title, maxTaskTitle) != t.Title:
		return PromptTask{}, taskErr("title must be one line of 1 to %d characters", maxTaskTitle)
	case f.On == "" && (f.App != "" || f.From != nil || f.Words != nil || f.Kind != "" || f.Type != ""):
		return PromptTask{}, taskErr("app, from, words, kind and type go with hook: one of %s", strings.Join(hooks.Kinds, ", "))
	case starts > 1:
		return PromptTask{}, taskErr("give one of cron, every, event and hook")
	case utf8.RuneCountInString(t.Prompt) > MaxTaskPrompt:
		return PromptTask{}, taskErr("the instruction has over %d characters", MaxTaskPrompt)
	case t.Prompt == "":
		return PromptTask{}, taskErr("the instruction below the header is empty")
	}
	return t, nil
}

// Encode writes the file ParseTask reads back as the same task.
func (t PromptTask) Encode() (string, error) {
	var b strings.Builder
	// A value that starts with a quote would read as a quoted one.
	title := strings.TrimLeft(textcap.Line(t.Title, maxTaskTitle), `"' `)
	b.WriteString("---\ntitle: " + title + "\n")
	line := func(key, v string) {
		if v != "" {
			b.WriteString(key + ": " + v + "\n")
		}
	}
	line("cron", t.Cron)
	if t.Every != "" {
		period, rest, _ := strings.Cut(t.Every, " ")
		line("every", period)
		if v, ok := strings.CutPrefix(rest, "around "); ok {
			line("around", v)
		}
		if v, ok := strings.CutPrefix(rest, "window "); ok {
			line("window", v)
		}
	}
	line("event", t.Event)
	if t.Hook != nil {
		line("hook", t.Hook.On)
		line("app", t.Hook.App)
		line("from", joined(t.Hook.From))
		line("words", joined(t.Hook.Words))
		line("kind", t.Hook.Kind)
		line("type", t.Hook.Type)
	}
	b.WriteString("enabled: " + strconv.FormatBool(t.Enabled) + "\n")
	line("model", t.Model)
	if t.Profile > 0 {
		line("profile", strconv.Itoa(t.Profile))
	}
	if t.LeaveOpen {
		line("leave-open", "true")
	}
	b.WriteString("---\n\n" + strings.TrimSpace(t.Prompt) + "\n")
	_, err := ParseTask(b.String())
	return b.String(), err
}

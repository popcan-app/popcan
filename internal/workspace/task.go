package workspace

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/cron"
)

var ErrTask = errors.New("workspace: TASK.md")

const (
	MaxTaskBytes  = 32 << 10
	maxTaskTitle  = 120
	maxTaskModel  = 80
	maxTaskHeader = 20
)

// PromptTask is a tasks/<slug>/TASK.md: a header between two --- lines and the instruction below it.
type PromptTask struct {
	Title string
	// Cron is empty for a task that is started by hand.
	Cron    string
	Enabled bool
	Model   string
	Prompt  string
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

// ParseTask reads a TASK.md. The header takes title, cron, enabled and model, one a line.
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
			if _, err := cron.Parse(val); err != nil {
				return PromptTask{}, taskErr("cron must have five fields, like 0 9 * * 1; leave it out for a task started by hand")
			}
			t.Cron = val
		case "enabled":
			if val != "true" && val != "false" {
				return PromptTask{}, taskErr("enabled must be true or false")
			}
			t.Enabled = val == "true"
		case "model":
			t.Model = val
		default:
			return PromptTask{}, taskErr("the header takes title, cron, enabled and model")
		}
	}
	switch {
	case t.Title == "" || len(t.Title) > maxTaskTitle:
		return PromptTask{}, taskErr("title must have 1 to %d bytes", maxTaskTitle)
	case len(t.Model) > maxTaskModel:
		return PromptTask{}, taskErr("model is too long")
	case t.Prompt == "":
		return PromptTask{}, taskErr("the instruction below the header is empty")
	}
	return t, nil
}

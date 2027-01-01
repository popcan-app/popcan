package claude

import (
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const synthetic = "<synthetic>"

type usage struct {
	Input   int64 `json:"input_tokens"`
	Output  int64 `json:"output_tokens"`
	Cached  int64 `json:"cache_read_input_tokens"`
	Written int64 `json:"cache_creation_input_tokens"`
}

func (u usage) clean() usage {
	return usage{Input: max(u.Input, 0), Output: max(u.Output, 0), Cached: max(u.Cached, 0), Written: max(u.Written, 0)}
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

type message struct {
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   usage           `json:"usage"`
}

type line struct {
	Type      string  `json:"type"`
	Subtype   string  `json:"subtype"`
	SessionID string  `json:"session_id"`
	Message   message `json:"message"`
	Error     string  `json:"error"`
	Event     struct {
		Type    string  `json:"type"`
		Message message `json:"message"`
		Usage   usage   `json:"usage"`
	} `json:"event"`
	RateLimit struct {
		Status   string  `json:"status"`
		ResetsAt float64 `json:"resetsAt"`
	} `json:"rate_limit_info"`
	IsError bool     `json:"is_error"`
	Usage   usage    `json:"usage"`
	Errors  []string `json:"errors"`
}

type decoder struct {
	session string
	model   string
	call    usage
	open    bool
	seen    usage
	failure string
	limited bool
	reset   time.Time
	// loads are calls that only bring the words of tools; they are no step of the work.
	loads map[string]bool
}

func (d *decoder) Line(raw []byte) []agentcli.Event {
	var l line
	if json.Unmarshal(raw, &l) != nil {
		return nil
	}
	var out []agentcli.Event
	switch l.Type {
	case "system":
		if l.Subtype == "init" && l.SessionID != "" && l.SessionID != d.session {
			d.session = l.SessionID
			out = append(out, agentcli.Session{ID: l.SessionID})
		}
	case "stream_event":
		out = d.stream(l)
	case "assistant":
		if l.Error != "" {
			d.failure = l.Error
			return nil
		}
		if l.Message.Model == synthetic {
			return nil
		}
		for _, b := range blocks(l.Message.Content) {
			switch {
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				out = append(out, agentcli.Text{Text: b.Text})
			case b.Type == "tool_use" && b.Name == toolSearch:
				d.loads[b.ID] = true
			case b.Type == "tool_use" && b.ID != "":
				use := agentcli.ToolUse{ID: b.ID, Name: strings.TrimPrefix(b.Name, "mcp__"+agentcli.ServerName+"__"), Input: b.Input}
				use.File, use.Writes = fileOf(b.Name, b.Input)
				out = append(out, use)
			}
		}
	case "user":
		for _, b := range blocks(l.Message.Content) {
			if b.Type == "tool_result" && b.ToolUseID != "" && !d.loads[b.ToolUseID] {
				out = append(out, agentcli.ToolResult{ID: b.ToolUseID, Text: plain(b.Content), Failed: b.IsError})
			}
		}
	case "rate_limit_event":
		if l.RateLimit.Status == "rejected" {
			d.limited = true
			if s := l.RateLimit.ResetsAt; s > 0 && s < 1e11 {
				d.reset = time.Unix(int64(s), 0)
			}
		}
	case "result":
		out = d.result(l)
	}
	return out
}

// fileOf is the file one of the CLI's own tools works on.
func fileOf(tool string, input json.RawMessage) (file string, writes bool) {
	switch tool {
	case "Read":
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		writes = true
	default:
		return "", false
	}
	var in struct {
		File     string `json:"file_path"`
		Notebook string `json:"notebook_path"`
	}
	_ = json.Unmarshal(input, &in)
	file = in.File
	if file == "" {
		file = in.Notebook
	}
	if !path.IsAbs(file) {
		file = path.Join(neutral, file)
	}
	return path.Clean(file), writes
}

func (d *decoder) stream(l line) []agentcli.Event {
	switch l.Event.Type {
	case "message_start":
		out := d.flush()
		d.model, d.call, d.open = l.Event.Message.Model, l.Event.Message.Usage.clean(), true
		return out
	case "message_delta":
		d.call.Output = max(d.call.Output, l.Event.Usage.Output)
	case "message_stop":
		return d.flush()
	}
	return nil
}

func (d *decoder) flush() []agentcli.Event {
	if !d.open {
		return nil
	}
	c := d.call
	d.open, d.call = false, usage{}
	d.seen = usage{Input: d.seen.Input + c.Input, Output: d.seen.Output + c.Output, Cached: d.seen.Cached + c.Cached, Written: d.seen.Written + c.Written}
	return []agentcli.Event{agentcli.Usage{Model: d.model, Calls: 1, Input: c.Input, Output: c.Output, Cached: c.Cached, Written: c.Written}}
}

func (d *decoder) result(l line) []agentcli.Event {
	out := d.flush()
	t := l.Usage.clean()
	rest := agentcli.Usage{
		Model: d.model, Input: max(t.Input-d.seen.Input, 0), Output: max(t.Output-d.seen.Output, 0),
		Cached: max(t.Cached-d.seen.Cached, 0), Written: max(t.Written-d.seen.Written, 0),
	}
	if rest.Input+rest.Output+rest.Cached+rest.Written > 0 {
		out = append(out, rest)
	}
	if !l.IsError {
		return append(out, agentcli.Done{})
	}
	switch {
	case lostSession(l.Errors):
		return append(out, agentcli.SessionLost{})
	case d.failure == "authentication_failed" || d.failure == "oauth_org_not_allowed":
		return append(out, agentcli.SignedOut{})
	case d.limited || d.failure == "rate_limit" || d.failure == "billing_error":
		return append(out, agentcli.Limited{Reset: d.reset})
	}
	return append(out, agentcli.Failed{})
}

func lostSession(errs []string) bool {
	for _, e := range errs {
		if strings.HasPrefix(e, "No conversation found") {
			return true
		}
	}
	return false
}

func blocks(raw json.RawMessage) []block {
	var out []block
	if json.Unmarshal(raw, &out) == nil {
		return out
	}
	return nil
}

func plain(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var b strings.Builder
	for _, c := range blocks(raw) {
		t := c.Text
		if c.Type == "image" {
			t = "[image]"
		}
		if t == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(t)
	}
	return b.String()
}

package codex

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	startType = "popcan.start"
	clockType = "popcan.clock"

	maxOpen = 4096
	// maxOffline is how often in a row the CLI may wait for the network before the run counts as failed.
	maxOffline = 10
)

// counts are tokens since the beginning of a conversation, as the CLI tells them: Input has the cached ones in it.
type counts struct {
	Input   int64 `json:"input_tokens"`
	Cached  int64 `json:"cached_input_tokens"`
	Written int64 `json:"cache_write_input_tokens"`
	Output  int64 `json:"output_tokens"`
}

type startLine struct {
	Type   string `json:"type"`
	Before counts `json:"before"`
}

var session = regexp.MustCompile(`^([0-9a-f-]{36})_(\d{1,15})_(\d{1,15})_(\d{1,15})_(\d{1,15})$`)

// join puts what a conversation has used into the session Popcan keeps, so the next run can tell its own part.
func join(thread string, c counts) string {
	if c == (counts{}) {
		return thread
	}
	s := fmt.Sprintf("%s_%d_%d_%d_%d", thread, c.Input, c.Cached, c.Written, c.Output)
	if !session.MatchString(s) {
		return thread
	}
	return s
}

func split(s string) (thread string, c counts) {
	m := session.FindStringSubmatch(s)
	if m == nil {
		return s, counts{}
	}
	for i, n := range []*int64{&c.Input, &c.Cached, &c.Written, &c.Output} {
		_, _ = fmt.Sscan(m[i+2], n)
	}
	return m[1], c
}

type line struct {
	Type    string  `json:"type"`
	Thread  string  `json:"thread_id"`
	Now     int64   `json:"now"`
	Before  *counts `json:"before"`
	Usage   *counts `json:"usage"`
	Message string  `json:"message"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	Item struct {
		ID        string          `json:"id"`
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Status    string          `json:"status"`
		Arguments json.RawMessage `json:"arguments"`
		Result    *struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"item"`
}

type decoder struct {
	thread  string
	before  counts
	now     time.Time
	open    map[string]bool
	offline int
}

func (d *decoder) Line(raw []byte) []agentcli.Event {
	var l line
	if json.Unmarshal(raw, &l) != nil {
		return plain(strings.TrimSpace(string(raw)))
	}
	switch l.Type {
	case startType:
		if d.thread == "" && l.Before != nil {
			d.before = *l.Before
		}
	case clockType:
		if d.thread == "" && l.Now > 0 {
			d.now = time.Unix(l.Now, 0).UTC()
		}
	case "thread.started":
		if l.Thread != "" && d.thread == "" {
			d.thread = l.Thread
			return []agentcli.Event{agentcli.Session{ID: join(d.thread, d.before)}}
		}
	case "item.started", "item.completed":
		d.offline = 0
		return d.item(l)
	case "error":
		if strings.HasPrefix(l.Message, "Reconnecting") {
			if d.offline++; d.offline == maxOffline {
				return []agentcli.Event{agentcli.Failed{}}
			}
		}
	case "turn.completed":
		return d.completed(l.Usage)
	case "turn.failed":
		return []agentcli.Event{ending(l.Error.Message, d.now)}
	}
	return nil
}

func (d *decoder) item(l line) []agentcli.Event {
	i, over := l.Item, l.Type == "item.completed"
	switch i.Type {
	case "agent_message":
		if over && strings.TrimSpace(i.Text) != "" {
			return []agentcli.Event{agentcli.Text{Text: i.Text}}
		}
	case "command_execution", "file_change":
		// Both are switched off, so one that worked means the wall has a hole.
		if over && i.Status == "completed" {
			return []agentcli.Event{agentcli.Failed{}}
		}
	case "mcp_tool_call":
		if i.ID == "" || i.Tool == "" {
			return nil
		}
		var out []agentcli.Event
		if !d.open[i.ID] {
			if len(d.open) >= maxOpen {
				return nil
			}
			d.open[i.ID] = true
			name := i.Tool
			if i.Server != agentcli.ServerName {
				name = i.Server + "." + i.Tool
			}
			out = append(out, agentcli.ToolUse{ID: i.ID, Name: name, Input: i.Arguments})
		}
		if over {
			delete(d.open, i.ID)
			r := agentcli.ToolResult{ID: i.ID, Failed: i.Status != "completed" || i.Error != nil}
			if i.Result != nil {
				var parts []string
				for _, c := range i.Result.Content {
					if c.Type == "text" {
						parts = append(parts, c.Text)
					}
				}
				r.Text = strings.Join(parts, "\n")
			}
			if i.Error != nil {
				r.Text = i.Error.Message
			}
			out = append(out, r)
		}
		return out
	}
	return nil
}

func (d *decoder) completed(u *counts) []agentcli.Event {
	var out []agentcli.Event
	if u != nil {
		b := d.before
		if u.Input < b.Input || u.Output < b.Output || u.Cached < b.Cached || u.Written < b.Written {
			b = counts{}
		}
		cached, written := max(u.Cached-b.Cached, 0), max(u.Written-b.Written, 0)
		out = append(out, agentcli.Usage{
			Calls: 1, Input: max(u.Input-b.Input-cached-written, 0), Output: max(u.Output-b.Output, 0), Cached: cached, Written: written,
		})
		if d.thread != "" {
			out = append(out, agentcli.Session{ID: join(d.thread, *u)})
		}
	}
	return append(out, agentcli.Done{})
}

// plain reads the messages the CLI writes before it has a conversation.
func plain(text string) []agentcli.Event {
	text, ok := strings.CutPrefix(text, "Error: ")
	switch {
	case !ok:
		return nil
	case strings.HasPrefix(text, "Not logged in"):
		return []agentcli.Event{agentcli.SignedOut{}}
	case strings.HasPrefix(text, "thread/resume") && strings.Contains(text, "no rollout found"):
		return []agentcli.Event{agentcli.SessionLost{}}
	}
	return nil
}

func ending(text string, now time.Time) agentcli.Event {
	switch {
	case strings.Contains(text, "hit your usage limit"), strings.HasPrefix(text, "Quota exceeded"), strings.HasPrefix(text, "To use Codex with your ChatGPT plan"):
		return agentcli.Limited{Reset: resetIn(text, now)}
	case strings.Contains(text, "log out and sign in again"), strings.HasPrefix(text, "unexpected status 401"):
		return agentcli.SignedOut{}
	}
	return agentcli.Failed{}
}

var resetRe = regexp.MustCompile(`try again at (?:([A-Z][a-z]{2}) (\d{1,2})(?:st|nd|rd|th), (\d{4}) )?(\d{1,2}:\d{2} [AP]M)`)

// resetIn reads the limit's end, in UTC as the recipe sets it. Without a date it is the next time the clock says so.
func resetIn(text string, now time.Time) time.Time {
	m := resetRe.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	if m[1] == "" {
		at, err := time.Parse("3:04 PM", m[4])
		if err != nil || now.IsZero() {
			return time.Time{}
		}
		end := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, time.UTC)
		if end.Before(now.Truncate(time.Minute)) {
			end = end.AddDate(0, 0, 1)
		}
		return end
	}
	at, err := time.Parse("Jan 2 2006 3:04 PM", strings.Join(m[1:], " "))
	if err != nil {
		return time.Time{}
	}
	return at
}

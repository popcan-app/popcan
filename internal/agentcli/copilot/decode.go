package copilot

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	beforeType = "popcan.before"
	afterType  = "popcan.after"
	endType    = "popcan.end"

	maxOpen   = 4096
	maxModels = 64
)

// tokens are what a conversation has used of one model since its beginning. Input has the cached ones in it.
type tokens struct {
	Input   int64 `json:"inputTokens"`
	Output  int64 `json:"outputTokens"`
	Cached  int64 `json:"cacheReadTokens"`
	Written int64 `json:"cacheWriteTokens"`
}

type line struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Session string `json:"sessionId"`
	Code    *int   `json:"code"`
	Data    struct {
		Session   string          `json:"sessionId"`
		Model     string          `json:"model"`
		Content   string          `json:"content"`
		Output    int64           `json:"outputTokens"`
		Call      string          `json:"toolCallId"`
		Tool      string          `json:"toolName"`
		Arguments json.RawMessage `json:"arguments"`
		Server    string          `json:"mcpServerName"`
		ServerOwn string          `json:"mcpToolName"`
		Success   bool            `json:"success"`
		Result    struct {
			Content string `json:"content"`
		} `json:"result"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		ErrorType string `json:"errorType"`
		Status    int    `json:"statusCode"`
		Provider  string `json:"providerErrorCode"`
		Models    map[string]struct {
			Usage tokens `json:"usage"`
		} `json:"modelMetrics"`
	} `json:"data"`
}

func (l line) sum() string { return fmt.Sprint(l.ID, l.Data.Models) }

type decoder struct {
	session string
	open    map[string]bool
	// part is where in the run the start script is: before, the CLI itself (empty) or after.
	part   string
	before map[string]tokens
	// sum is the log's newest sum from before the run. The same one afterwards means that the run wrote none.
	sum, after string
	sent       map[string]int64
	why        agentcli.Event
}

func (d *decoder) Line(raw []byte) []agentcli.Event {
	var l line
	if json.Unmarshal(raw, &l) != nil {
		d.plain(strings.TrimSpace(string(raw)))
		return nil
	}
	switch l.Type {
	case beforeType, afterType:
		d.part = l.Type
	case "session.shutdown":
		return d.used(l)
	case "session.start", "session.resume":
		d.part = ""
		return d.named(l.Data.Session)
	case "result":
		return d.named(l.Session)
	case "assistant.message":
		if d.part != "" {
			d.stopped(l)
			return nil
		}
		var out []agentcli.Event
		if strings.TrimSpace(l.Data.Content) != "" {
			out = append(out, agentcli.Text{Text: l.Data.Content})
		}
		n := max(l.Data.Output, 0)
		if _, known := d.sent[l.Data.Model]; known || len(d.sent) < maxModels {
			d.sent[l.Data.Model] += n
		}
		return append(out, agentcli.Usage{Model: l.Data.Model, Calls: 1, Output: n})
	case "tool.execution_start":
		if l.Data.Call == "" || l.Data.Tool == "" || d.open[l.Data.Call] || len(d.open) >= maxOpen {
			return nil
		}
		d.open[l.Data.Call] = true
		name := l.Data.Tool
		if l.Data.Server == agentcli.ServerName && l.Data.ServerOwn != "" {
			name = l.Data.ServerOwn
		}
		return []agentcli.Event{agentcli.ToolUse{ID: l.Data.Call, Name: name, Input: l.Data.Arguments}}
	case "tool.execution_complete":
		if !d.open[l.Data.Call] {
			return nil
		}
		delete(d.open, l.Data.Call)
		r := agentcli.ToolResult{ID: l.Data.Call, Text: l.Data.Result.Content, Failed: !l.Data.Success}
		if r.Failed && l.Data.Error.Message != "" {
			r.Text = l.Data.Error.Message
		}
		return []agentcli.Event{r}
	case "session.error":
		switch {
		case l.Data.ErrorType == "authentication", l.Data.Status == 401:
			d.why = agentcli.SignedOut{}
		case l.Data.ErrorType == "quota", l.Data.Status == 402, l.Data.Provider == "quota_exceeded":
			d.why = agentcli.Limited{}
		default:
			d.why = agentcli.Failed{}
		}
	case endType:
		switch {
		case l.Code == nil:
		case *l.Code == 0 && d.session != "":
			return []agentcli.Event{agentcli.Done{}}
		case d.why != nil:
			return []agentcli.Event{d.why}
		default:
			return []agentcli.Event{agentcli.Failed{}}
		}
	}
	return nil
}

func (d *decoder) named(id string) []agentcli.Event {
	if id == "" || id == d.session {
		return nil
	}
	d.session = id
	return []agentcli.Event{agentcli.Session{ID: id}}
}

// stopped adds what a run that was cut off had told already, since the CLI sums it up only with the next one.
func (d *decoder) stopped(l line) {
	b, known := d.before[l.Data.Model]
	if d.part != beforeType || !known && len(d.before) >= maxModels {
		return
	}
	b.Output += max(l.Data.Output, 0)
	d.before[l.Data.Model] = b
}

// used corrects what the messages said: they count only the output.
func (d *decoder) used(l line) []agentcli.Event {
	if d.part == beforeType {
		d.sum = l.sum()
		for m, u := range l.Data.Models {
			if len(d.before) < maxModels {
				d.before[m] = u.Usage
			}
		}
		return nil
	}
	if d.part != afterType || d.after != "" || l.sum() == d.sum {
		return nil
	}
	d.after = l.sum()
	var out []agentcli.Event
	for _, m := range slices.Sorted(maps.Keys(l.Data.Models)) {
		u, b := l.Data.Models[m].Usage, d.before[m]
		if u.Input < b.Input || u.Output < b.Output || u.Cached < b.Cached || u.Written < b.Written {
			b = tokens{}
		}
		cached, written := max(u.Cached-b.Cached, 0), max(u.Written-b.Written, 0)
		c := agentcli.Usage{
			Model: m, Input: max(u.Input-b.Input-cached-written, 0), Output: max(u.Output-b.Output-d.sent[m], 0), Cached: cached, Written: written,
		}
		if c != (agentcli.Usage{Model: m}) && len(out) < maxModels {
			out = append(out, c)
		}
	}
	return out
}

// plain reads the messages the CLI writes before it has a session.
func (d *decoder) plain(text string) {
	// The vendor's answer comes on a line of its own. The same message without a 401 means that GitHub was not reached.
	if strings.HasPrefix(text, "Failed to fetch OAuth user login (401)") {
		d.why = agentcli.SignedOut{}
		return
	}
	switch text, ok := strings.CutPrefix(text, "Error: "); {
	case !ok:
	case strings.HasPrefix(text, "No authentication information found"):
		d.why = agentcli.SignedOut{}
	case strings.HasPrefix(text, "No session, task, or name matched"):
		d.why = agentcli.SessionLost{}
	}
}

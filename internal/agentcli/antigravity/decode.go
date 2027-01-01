package antigravity

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	mcpTool  = "call_mcp_tool"
	readTool = "read_file"
	// projectDir is where the CLI starts.
	projectDir = "/tmp/work"
	// schemaDir has the schemas of the MCP tools, which the CLI reads before a call.
	schemaDir = home + "/" + data + "/mcp/"

	maxSteps = 4096
	maxText  = 4 << 20
)

type usage struct {
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
	Cached int64 `json:"cache_read_tokens"`
}

type line struct {
	Event        string `json:"event"`
	Conversation string `json:"conversation_id"`
	Init         struct {
		Model string `json:"model"`
	} `json:"init"`
	Step struct {
		Index int64  `json:"step_index"`
		State string `json:"state"`
		Type  string `json:"step_type"`
		Text  string `json:"text_delta"`
		Usage *usage `json:"usage"`
		Tool  struct {
			Name       string          `json:"name"`
			Parameters json.RawMessage `json:"parameters"`
			Output     json.RawMessage `json:"output"`
			Error      *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"tool_info"`
	} `json:"step_update"`
	Result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	} `json:"result"`
}

type step struct {
	text strings.Builder
	used bool
	over bool
}

type decoder struct {
	session string
	model   string
	steps   map[int64]*step
}

func (d *decoder) Line(raw []byte) []agentcli.Event {
	var l line
	if json.Unmarshal(raw, &l) != nil {
		return nil
	}
	switch l.Event {
	case "init":
		d.model = l.Init.Model
		if l.Conversation != "" && l.Conversation != d.session {
			d.session = l.Conversation
			return []agentcli.Event{agentcli.Session{ID: l.Conversation}}
		}
	case "step_update":
		return d.step(l)
	case "result":
		return []agentcli.Event{ending(l.Result.Status, l.Result.Error)}
	}
	return nil
}

func (d *decoder) step(l line) []agentcli.Event {
	u := l.Step
	s := d.steps[u.Index]
	if s == nil {
		if len(d.steps) >= maxSteps {
			return nil
		}
		s = &step{}
		d.steps[u.Index] = s
	}
	last := u.State != "ACTIVE"
	if s.over {
		return nil
	}
	s.over = last
	var out []agentcli.Event
	switch u.Type {
	case "agent_response":
		if s.text.Len()+len(u.Text) <= maxText {
			s.text.WriteString(u.Text)
		}
		if !last {
			return nil
		}
		if t := s.text.String(); strings.TrimSpace(t) != "" {
			out = append(out, agentcli.Text{Text: strings.TrimRight(t, "\n")})
		}
		s.text.Reset()
		if u.Usage != nil {
			in := max(u.Usage.Input, 0)
			cached := min(max(u.Usage.Cached, 0), in)
			out = append(out, agentcli.Usage{Model: d.model, Calls: 1, Input: in - cached, Output: max(u.Usage.Output, 0), Cached: cached})
		}
	case "tool":
		file, writes := fileOf(u.Tool.Name, u.Tool.Parameters)
		if u.Tool.Name == "" || u.Tool.Name == readTool && strings.HasPrefix(file, schemaDir) {
			return nil
		}
		id := strconv.FormatInt(u.Index, 10)
		if !s.used {
			s.used = true
			name, in := u.Tool.Name, u.Tool.Parameters
			if name == mcpTool {
				name, in = called(in)
			}
			out = append(out, agentcli.ToolUse{ID: id, Name: name, Input: in, File: file, Writes: writes})
		}
		if last {
			r := agentcli.ToolResult{ID: id, Text: plain(u.Tool.Output), Failed: u.State != "DONE" || u.Tool.Error != nil}
			if u.Tool.Error != nil {
				r.Text = u.Tool.Error.Message
			}
			out = append(out, r)
		}
	}
	return out
}

// fileOf is the file one of the CLI's own tools works on.
func fileOf(tool string, raw json.RawMessage) (file string, writes bool) {
	switch tool {
	case readTool:
	case "write_file", "edit_file":
		writes = true
	default:
		return "", false
	}
	var p struct{ Path string }
	_ = json.Unmarshal(raw, &p)
	if !path.IsAbs(p.Path) {
		p.Path = path.Join(projectDir, p.Path)
	}
	return path.Clean(p.Path), writes
}

// called unwraps the one tool the CLI has for every MCP call.
func called(raw json.RawMessage) (string, json.RawMessage) {
	var p struct {
		Server string          `json:"ServerName"`
		Tool   string          `json:"ToolName"`
		Args   json.RawMessage `json:"Arguments"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Server != agentcli.ServerName || p.Tool == "" {
		return mcpTool, raw
	}
	return p.Tool, p.Args
}

func ending(status, text string) agentcli.Event {
	if status == "SUCCESS" {
		return agentcli.Done{}
	}
	switch low := strings.ToLower(text); {
	case strings.HasPrefix(low, "conversation ") && strings.HasSuffix(low, " not found"):
		return agentcli.SessionLost{}
	case strings.HasPrefix(low, "authentication "), strings.Contains(text, "Status: UNAUTHENTICATED"):
		return agentcli.SignedOut{}
	case strings.Contains(text, "RESOURCE_EXHAUSTED"), strings.Contains(low, "quota"):
		return agentcli.Limited{}
	}
	return agentcli.Failed{}
}

func plain(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil || len(raw) == 0 {
		return s
	}
	return string(raw)
}

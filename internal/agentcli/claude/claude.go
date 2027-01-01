// Package claude runs the official Claude Code CLI, unmodified and signed in by the owner, as an external agent.
package claude

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	ID      = "claude"
	Version = "2.1.332"

	image   = "node:22-bookworm-slim@sha256:bb1bfa8eeb0ecbb463fc52f1b689d147b73f53cc57ab6cf0d22eb27504e27070"
	binary  = "lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe"
	sumARM  = "50c305fcb8912851ce774429131d94ed6f84edbe3d8d0ed7a59dade5d893acc0"
	sumX64  = "a2df1f41bb00250992926420d0063f89b127cb81abdd284dbefb80c50ff1d026"
	maxChar = 400_000
)

const (
	promptFile = "prompt"
	systemFile = "system"
	mcpFile    = "mcp.json"
	// settingsFile is the only settings the CLI reads in a run with files.
	settingsFile = "settings.json"
	// neutral is an empty folder of the image nobody can write to.
	neutral   = "/srv"
	fileTools = "Read,Edit,Write,Glob,Grep"
	// toolSearch loads the tools of Popcan by need: whole they are 110 KB in every request, as names 2 KB.
	toolSearch = "ToolSearch"
)

// settings switch off all a file of the workspace could make the CLI run, also where a flag already does.
func settings() map[string]any {
	deny := []string{"Bash", "WebFetch", "WebSearch", "Task", "Skill", "NotebookEdit"}
	for _, dir := range []string{"home", "root", "proc", "sys", "dev", "run", "var", "etc", "opt", "tmp"} {
		deny = append(deny, "Read(//"+dir+"/**)", "Edit(//"+dir+"/**)")
	}
	deny = append(deny, "Edit(/"+agentcli.PackagesDir+"/**)")
	return map[string]any{
		"disableAllHooks": true,
		"permissions":     map[string]any{"blockReadsOutsideWorkingDirectories": true, "disableBypassPermissionsMode": "disable", "deny": deny},
	}
}

type Adapter struct{}

func New() Adapter { return Adapter{} }

func (Adapter) Info() agentcli.Info {
	return agentcli.Info{
		ID: ID, Name: "Claude Code", Vendor: "Anthropic", TermsURL: "https://code.claude.com/docs/en/legal-and-compliance",
		Models: []string{"opus", "sonnet", "haiku"},
		Quick:  "haiku", QuickReplies: true, OwnerOnly: true,
		Network: agentcli.Network{
			Install: agentcli.Hosts{"registry.npmjs.org"},
			Run:     agentcli.Hosts{"api.anthropic.com", "claude.ai", "claude.com", "platform.claude.com"},
		},
		Capabilities: agentcli.Capabilities{Resume: true, Model: true, SystemPrompt: true, Files: true},
	}
}

func (Adapter) Recipe() agentcli.Recipe {
	return agentcli.Recipe{
		Image: image, User: "1000:1000", Home: "/home/node", Version: Version,
		Install:  `npm install -g --prefix "$HOME" --cache /tmp/npm --no-audit --no-fund @anthropic-ai/claude-code@` + Version,
		Program:  binary,
		Programs: map[string]string{"x86_64": sumX64, "aarch64": sumARM},
		Path:     "bin",
		Env: map[string]string{
			"DISABLE_UPDATES": "1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
			"CLAUDE_CODE_DISABLE_FEATURE_FLAGS": "1", "CLAUDE_CODE_DISABLE_ORG_MEMORY": "1",
		},
		History: []string{
			".claude/projects", ".claude/todos", ".claude/sessions", ".claude/debug", ".claude/history.jsonl",
			".claude/backups", ".claude/plans", ".claude/paste-cache", ".cache/claude-cli-nodejs",
		},
	}
}

func (Adapter) SignIn() agentcli.SignIn {
	return agentcli.SignIn{
		Command: []string{"claude", "auth", "login"},
		Hosts:   []string{"claude.ai", "claude.com", "platform.claude.com"},
		Probe:   []string{"claude", "auth", "status"},
	}
}

func (Adapter) ToolMeta() map[string]any {
	return map[string]any{"anthropic/maxResultSizeChars": maxChar}
}

type mcpServer struct {
	Type       string            `json:"type"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
	Timeout    int64             `json:"timeout"`
	AlwaysLoad bool              `json:"alwaysLoad"`
}

// byNeed names the tools: the CLI would do it in an attachment, and those are off.
func byNeed(t agentcli.Turn) string {
	if t.Quick || len(t.Tools) == 0 {
		return ""
	}
	prefix := "mcp__" + agentcli.ServerName + "__"
	return "\n\nPopcan's tools are loaded by need. " + toolSearch + " with the query select:" + prefix + "docs_get," + prefix + "device_tap loads each one you name; load at once all that the next steps need. They stay loaded. All of them, each with " + prefix + " before its name: " + strings.Join(t.Tools, ", ") + "."
}

func (Adapter) Turn(t agentcli.Turn) (agentcli.Command, error) {
	if t.Prompt == "" || t.MCP.URL == "" || t.MCP.Token == "" {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	conf, err := json.Marshal(map[string]any{"mcpServers": map[string]mcpServer{agentcli.ServerName: {
		Type: "http", URL: t.MCP.URL, Headers: map[string]string{"Authorization": "Bearer " + t.MCP.Token},
		Timeout: t.MCP.CallTimeout.Milliseconds(), AlwaysLoad: false,
	}}})
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	files := map[string][]byte{promptFile: []byte(literal(t.Prompt))}
	tools, allowed, dir := "", []string{"mcp__" + agentcli.ServerName}, ""
	if !t.Quick {
		tools, allowed = toolSearch, append(allowed, toolSearch)
	}
	argv := []string{"claude", "-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--system-prompt-snapshot", "off"}
	if t.Workspace {
		if files[settingsFile], err = json.Marshal(settings()); err != nil {
			return agentcli.Command{}, agentcli.ErrTurn
		}
		tools, dir = strings.TrimSuffix(fileTools+","+tools, ","), neutral
		allowed = append(allowed, "Read(/"+agentcli.WorkspaceDir+"/**)", "Edit(/"+agentcli.WorkspaceDir+"/**)", "Read(/"+agentcli.PackagesDir+"/**)")
		argv = append(argv, "--restricted", "--add-dir", agentcli.WorkspaceDir, agentcli.PackagesDir, "--settings", path.Join(agentcli.InputDir, settingsFile))
	}
	argv = append(argv, "--tools", tools, "--setting-sources", "", "--disable-slash-commands", "--no-chrome", "--strict-mcp-config")
	if t.Quick {
		argv = append(argv, "--effort", "low", "--no-session-persistence")
	} else {
		files[mcpFile] = conf
		argv = append(append(argv, "--mcp-config", path.Join(agentcli.InputDir, mcpFile), "--allowedTools"), allowed...)
	}
	argv = append(argv, "--permission-mode", "dontAsk")
	if t.System != "" {
		files[systemFile] = []byte(t.System + byNeed(t))
		argv = append(argv, "--system-prompt-file", path.Join(agentcli.InputDir, systemFile))
	}
	if t.Model != "" {
		argv = append(argv, "--model", t.Model)
	}
	if t.Session != "" && !t.Quick {
		argv = append(argv, "--resume", t.Session)
	}
	return agentcli.Command{Argv: argv, Files: files, Stdin: promptFile, Dir: dir, Env: map[string]string{
		"CLAUDE_CODE_DISABLE_ATTACHMENTS":         "1",
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY":         "1",
		"CLAUDE_CODE_DISABLE_CLAUDE_MDS":          "1",
		"CLAUDE_CODE_DISABLE_BACKGROUND_TASKS":    "1",
		"CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS":      "0",
		"CLAUDE_CODE_MAX_RETRIES":                 "3",
		"ENABLE_CLAUDEAI_MCP_SERVERS":             "false",
		"ENABLE_TOOL_SEARCH":                      "true",
		"MAX_MCP_OUTPUT_TOKENS":                   strconv.Itoa(maxChar / 3),
		"CLAUDE_CODE_DISABLE_TERMINAL_TITLE":      "1",
		"CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY":     "1",
		"CLAUDE_CODE_DISABLE_FILE_CHECKPOINTING":  "1",
		"CLAUDE_CODE_DISABLE_ARTIFACT":            "1",
		"CLAUDE_CODE_DISABLE_CRON":                "1",
		"CLAUDE_CODE_DISABLE_WORKFLOWS":           "1",
		"CLAUDE_CODE_DISABLE_BUNDLED_SKILLS":      "1",
		"CLAUDE_CODE_DISABLE_FAST_MODE":           "1",
		"CLAUDE_CODE_DISABLE_AGENT_VIEW":          "1",
		"CLAUDE_CODE_DISABLE_WEB_FETCH":           "1",
		"CLAUDE_CODE_DISABLE_MCP_TASKS":           "1",
		"CLAUDE_CODE_DISABLE_ADVISOR_TOOL":        "1",
		"CLAUDE_AGENT_SDK_DISABLE_BUILTIN_AGENTS": "1",
		"DISABLE_BUG_COMMAND":                     "1",
		"DISABLE_FEEDBACK_COMMAND":                "1",
		"XDG_CACHE_HOME":                          "/tmp/.cache",
	}}, nil
}

// literal keeps the CLI from running a message that starts with a slash as one of its own commands.
func literal(prompt string) string {
	if strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		return "Message:\n" + prompt
	}
	return prompt
}

func (Adapter) Decoder() agentcli.Decoder { return &decoder{loads: map[string]bool{}} }

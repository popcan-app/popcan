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
)

type Adapter struct{}

func New() Adapter { return Adapter{} }

func (Adapter) Info() agentcli.Info {
	return agentcli.Info{
		ID: ID, Name: "Claude Code", Vendor: "Anthropic", TermsURL: "https://code.claude.com/docs/en/legal-and-compliance",
		Models:       []string{"opus", "sonnet", "haiku"},
		Capabilities: agentcli.Capabilities{Resume: true, Model: true, SystemPrompt: true},
	}
}

func (Adapter) Recipe() agentcli.Recipe {
	return agentcli.Recipe{
		Image: image, User: "1000:1000", Home: "/home/node", Version: Version,
		Install:  `npm install -g --prefix "$HOME" --cache /tmp/npm --no-audit --no-fund @anthropic-ai/claude-code@` + Version,
		Program:  binary,
		Programs: map[string]string{"x86_64": sumX64, "aarch64": sumARM},
		Path:     "bin",
		Env:      map[string]string{"DISABLE_UPDATES": "1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"},
		History:  []string{".claude/projects", ".claude/todos", ".claude/sessions", ".claude/debug", ".claude/history.jsonl"},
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

func (Adapter) Turn(t agentcli.Turn) (agentcli.Command, error) {
	if t.Prompt == "" || t.MCP.URL == "" || t.MCP.Token == "" {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	conf, err := json.Marshal(map[string]any{"mcpServers": map[string]mcpServer{agentcli.ServerName: {
		Type: "http", URL: t.MCP.URL, Headers: map[string]string{"Authorization": "Bearer " + t.MCP.Token},
		Timeout: t.MCP.CallTimeout.Milliseconds(), AlwaysLoad: true,
	}}})
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	argv := []string{
		"claude", "-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--tools", "", "--setting-sources", "", "--disable-slash-commands", "--no-chrome",
		"--strict-mcp-config", "--mcp-config", path.Join(agentcli.InputDir, mcpFile),
		"--allowedTools", "mcp__" + agentcli.ServerName, "--permission-mode", "dontAsk",
	}
	files := map[string][]byte{promptFile: []byte(literal(t.Prompt)), mcpFile: conf}
	if t.System != "" {
		files[systemFile] = []byte(t.System)
		argv = append(argv, "--system-prompt-file", path.Join(agentcli.InputDir, systemFile))
	}
	if t.Model != "" {
		argv = append(argv, "--model", t.Model)
	}
	if t.Session != "" {
		argv = append(argv, "--resume", t.Session)
	}
	return agentcli.Command{Argv: argv, Files: files, Stdin: promptFile, Env: map[string]string{
		"CLAUDE_CODE_DISABLE_ATTACHMENTS":        "1",
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY":        "1",
		"CLAUDE_CODE_DISABLE_CLAUDE_MDS":         "1",
		"CLAUDE_CODE_DISABLE_BACKGROUND_TASKS":   "1",
		"CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS":     "0",
		"CLAUDE_CODE_MAX_RETRIES":                "3",
		"ENABLE_CLAUDEAI_MCP_SERVERS":            "false",
		"ENABLE_TOOL_SEARCH":                     "false",
		"MAX_MCP_OUTPUT_TOKENS":                  strconv.Itoa(maxChar / 3),
		"CLAUDE_CODE_DISABLE_TERMINAL_TITLE":     "1",
		"CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY":    "1",
		"CLAUDE_CODE_DISABLE_FILE_CHECKPOINTING": "1",
	}}, nil
}

// literal keeps the CLI from running a message that starts with a slash as one of its own commands.
func literal(prompt string) string {
	if strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		return "Message:\n" + prompt
	}
	return prompt
}

func (Adapter) Decoder() agentcli.Decoder { return &decoder{} }

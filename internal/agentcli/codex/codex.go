// Package codex runs the official Codex CLI, unmodified and signed in by the owner, as an external agent.
package codex

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/npm"
)

const (
	ID      = "codex"
	Version = "0.178.0"

	home     = "/home/node"
	data     = ".codex"
	authFile = home + "/" + data + "/auth.json"
	// neutral is an empty folder of the image nobody can write to.
	neutral = "/srv"
	// maxOutput is how many tokens of one tool's answer reach the model.
	maxOutput = 100_000
	// maxAnswer is for models that call tools from JavaScript: what a script prints is cut in the middle at 10000 tokens,
	// which are 40000 bytes to the CLI, and no setting changes that.
	maxAnswer = 32_000

	promptFile = "prompt"
	systemFile = "system"
	tokenFile  = "token"
	startFile  = "start.json"
)

// start takes away what the CLI reads from its home even with --ignore-user-config, where nothing of it belongs. It keeps the run's token and the system prompt out of what the engine shows about the container. It says first what
// the conversation has used before, since the CLI counts from its beginning, and the time, since the CLI leaves out the
// day when a limit ends today.
const start = `in=` + agentcli.InputDir + `
cd "$HOME/` + data + `" && rm -rf -- AGENTS.md AGENTS.override.md skills prompts rules agents plugins hooks.json config.toml "$HOME/.agents"
cd ` + neutral + ` || exit 1
cat "$in/` + startFile + `"
printf '{"type":"` + clockType + `","now":%s}\n' "$(date +%s)"
POPCAN_RUN="$(cat "$in/` + tokenFile + `")"
export POPCAN_RUN
exec codex -c "developer_instructions=$(cat "$in/` + systemFile + `")" "$@" 2>&1`

// startQuick is start for a run that gets no tools of Popcan and has Popcan's text as its only system prompt.
var startQuick = strings.Replace(start, `-c "developer_instructions=$(cat "$in/`+systemFile+`")" `, "", 1)

// off are the features with tools of their own, or that load or run something Popcan did not give.
var off = []string{
	"shell_tool", "view_image", "multi_agent", "goals", "apps", "plugins", "hooks", "tool_suggest", "image_generation",
	"browser_use", "browser_use_external", "browser_use_full_cdp_access", "computer_use", "in_app_browser", "sleep_tool",
	"remote_plugin", "skill_mcp_dependency_install", "shell_snapshot", "daemon_auto_start",
}

var settings = []string{
	`approval_policy="never"`, `web_search="disabled"`, `cli_auth_credentials_store="file"`,
	"project_doc_max_bytes=0", "skills.bundled.enabled=false", "agents.enabled=false",
	"tools.update_plan.enabled=false", "tools.experimental_request_user_input.enabled=false",
	"include_environment_context=false", "include_permissions_instructions=false", "include_apps_instructions=false",
	"analytics.enabled=false", "check_for_update_on_startup=false", "tool_output_token_limit=" + strconv.Itoa(maxOutput),
}

type Adapter struct{}

func New() Adapter { return Adapter{} }

func (Adapter) Info() agentcli.Info {
	return agentcli.Info{
		ID: ID, Name: "Codex", Vendor: "OpenAI", TermsURL: "https://openai.com/policies/terms-of-use/",
		Models: []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6-luna"},
		Quick:  "gpt-6-luna", QuickReplies: true, Answer: maxAnswer,
		Network: agentcli.Network{
			Install: agentcli.Hosts{npm.Registry},
			Run:     agentcli.Hosts{"chatgpt.com", "auth.openai.com"},
		},
		Capabilities: agentcli.Capabilities{Resume: true, Model: true, SystemPrompt: true},
	}
}

func (Adapter) Recipe() agentcli.Recipe {
	archive := func(arch, sum, triple string) npm.Archive {
		return npm.Archive{Path: "@openai/codex/-/codex-" + Version + "-linux-" + arch + ".tgz", Sum: sum, Dir: "package/vendor/" + triple}
	}
	env := npm.Env()
	env["TZ"] = "UTC"
	history := []string{
		data + "/sessions", data + "/archived_sessions", data + "/session_index.jsonl", data + "/history.jsonl",
		data + "/log", data + "/tmp", data + "/shell_snapshots",
	}
	for _, db := range []string{"state_5", "thread_history_1", "turn_metadata_1", "logs_2", "queue_1", "goals_1", "memories_1"} {
		for _, end := range []string{"", "-wal", "-shm"} {
			history = append(history, data+"/"+db+".sqlite"+end)
		}
	}
	return agentcli.Recipe{
		Image: npm.Image, User: "1000:1000", Home: home, Version: Version,
		Install: npm.Install(map[string]npm.Archive{
			"x86_64":  archive("x64", "8e5bdc15a331b143e1c35863af855f29c1d420d97d5548906aa412a0ba3058ef", "x86_64-unknown-linux-musl"),
			"aarch64": archive("arm64", "634b235ced4f217344ba3a3a3d6ed21decdf41c87e9a0f59477ae87c9335950d", "aarch64-unknown-linux-musl"),
		}),
		Program: "bin/codex",
		Programs: map[string]string{
			"x86_64":  "fd1a66f8a2b9da897fab5da8918ed8fa34c821e16ab15c1ecf3dc82dce89d3f4",
			"aarch64": "fc56ff3620a5b77ec2514f989311e9fcfd5ecef297d2bd8586fa88fa39ee3511",
		},
		Path: "bin", Env: env, History: history,
	}
}

var userCode = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4,5}\b`)

func (Adapter) SignIn() agentcli.SignIn {
	return agentcli.SignIn{
		Command: []string{"codex", "-c", "cli_auth_credentials_store=file", "login", "--device-auth"},
		Hosts:   []string{"auth.openai.com"},
		Code:    userCode,
		Probe:   []string{"codex", "-c", "cli_auth_credentials_store=file", "login", "status"},
		Drop:    []string{"rm", "-f", "--", authFile},
	}
}

func (Adapter) ToolMeta() map[string]any { return nil }

func quoted(s string) ([]byte, error) {
	b, err := json.Marshal(s)
	return []byte(strings.ReplaceAll(string(b), "\x7f", `\u007f`)), err
}

func (Adapter) Turn(t agentcli.Turn) (agentcli.Command, error) {
	if t.Prompt == "" || t.MCP.URL == "" || t.MCP.Token == "" {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	thread, before := split(t.Session)
	first, err := json.Marshal(startLine{Type: startType, Before: before})
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	system, err := quoted(t.System)
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	url, err := quoted(t.MCP.URL)
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	script := start
	if t.Quick {
		script, system, thread = startQuick, []byte(t.System), ""
	}
	argv := []string{
		"sh", "-c", script, "codex", "exec", "--json", "--strict-config", "--ignore-user-config", "--ignore-rules",
		"--skip-git-repo-check", "--sandbox", "read-only",
	}
	if t.Quick {
		argv = append(argv, "--ephemeral", "--disable", "code_mode_host", "-c", `model_reasoning_effort="low"`, "-c", `model_instructions_file="`+agentcli.InputDir+"/"+systemFile+`"`)
	} else {
		argv = append(argv, "-c", fmt.Sprintf(`mcp_servers.%s={url=%s,bearer_token_env_var="POPCAN_RUN",tool_timeout_sec=%d,required=true,default_tools_approval_mode="approve"}`,
			agentcli.ServerName, url, int64(t.MCP.CallTimeout.Seconds())))
	}
	for _, s := range settings {
		argv = append(argv, "-c", s)
	}
	for _, f := range off {
		argv = append(argv, "--disable", f)
	}
	if t.Model != "" {
		argv = append(argv, "--model", t.Model)
	}
	if thread != "" {
		argv = append(argv, "resume", thread)
	}
	return agentcli.Command{
		Argv: append(argv, "-"), Stdin: promptFile, Dir: neutral,
		Files: map[string][]byte{promptFile: []byte(t.Prompt), systemFile: system, tokenFile: []byte(t.MCP.Token), startFile: append(first, '\n')},
		// Without an execution environment the CLI has nothing to run a command, write a file or open an image in.
		Env: map[string]string{"CODEX_EXEC_SERVER_URL": "none"},
	}, nil
}

func (Adapter) Decoder() agentcli.Decoder { return &decoder{open: map[string]bool{}} }

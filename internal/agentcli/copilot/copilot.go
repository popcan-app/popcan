// Package copilot runs the official GitHub Copilot CLI, unmodified and signed in by the owner, as an external agent.
package copilot

import (
	"encoding/json"
	"path"
	"regexp"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/npm"
)

const (
	ID      = "copilot"
	Version = "1.0.128"

	home   = "/home/node"
	data   = ".copilot"
	config = home + "/" + data + "/config.json"
	// neutral is an empty folder of the image nobody can write to.
	neutral = "/srv"

	promptFile = "prompt"
	mcpFile    = "mcp.json"
	signIn     = "copilot-sign-in"
)

// The program unpacks the code it runs. That happens at install, from the checked archive, so the code lies beside the
// program, which no run can write to, and not in the agent's home.
// The CLI keeps a sign-in outside a keychain only when this setting says so, and has no command for it.
const wrapper = `
mkdir -p "$HOME/bin"
mv "$HOME/copilot" "$HOME/bin/copilot"
COPILOT_SEA_EXTRACT_ONLY=1 COPILOT_PKG_CACHE_HOME="$HOME" "$HOME/bin/copilot" --no-auto-update --version
ls "$HOME"/pkg/*/` + Version + `/.extraction-complete
cat > "$HOME/bin/` + signIn + `" <<'END'
#!/bin/sh
set -e
umask 077
mkdir -p "$HOME/` + data + `"
echo '{"storeTokenPlaintext":true}' > "$HOME/` + data + `/settings.json"
exec copilot login --device-code
END
chmod 755 "$HOME/bin/` + signIn + `"`

// start takes away what could configure the CLI from its home, where nothing of it belongs. Then it runs the CLI and adds
// what its own output leaves out: the tokens of a conversation, which it writes to its log from the beginning of the
// conversation, before and after the run. The messages after the last sum are those of a run that was cut off.
const start = `cd "$HOME/` + data + `" && rm -rf -- mcp-config.json lsp-config.json copilot-instructions.md AGENTS.md instructions hooks agents skills extensions installed-plugins pkg "$HOME/.agents" "$HOME/.claude"
cd ` + neutral + ` || exit 1
used() { awk '/"type":"session.shutdown"/ { n = 0; l[++n] = $0; next } /"type":"assistant.message"/ { l[++n] = $0 } END { for (i = 1; i <= n; i++) print l[i] }' "$HOME/` + data + `/session-state/$1/events.jsonl" 2>/dev/null; }
id="$1"
shift
if [ -n "$id" ]; then
  printf '{"type":"` + beforeType + `"}\n'
  used "$id"
  set -- --resume="$id" "$@"
else
  id="$(cat /proc/sys/kernel/random/uuid)"
  set -- --session-id="$id" "$@"
fi
copilot "$@" 2>&1
code=$?
printf '\n{"type":"` + afterType + `"}\n'
used "$id"
printf '\n{"type":"` + endType + `","code":%d}\n' "$code"`

type Adapter struct{}

func New() Adapter { return Adapter{} }

func (Adapter) Info() agentcli.Info {
	return agentcli.Info{
		ID: ID, Name: "GitHub Copilot CLI", Vendor: "GitHub",
		TermsURL: "https://docs.github.com/en/site-policy/github-terms/github-terms-for-additional-products-and-features",
		Models:   []string{"claude-sonnet-5.5", "gpt-6.2-sol", "gemini-3.8-flash"},
		Quick:    "gemini-3.8-flash",
		Network: agentcli.Network{
			Install: agentcli.Hosts{npm.Registry},
			Run:     agentcli.Hosts{"github.com", "api.github.com", ".githubcopilot.com"},
		},
		Capabilities: agentcli.Capabilities{Resume: true, Model: true},
	}
}

func (Adapter) Recipe() agentcli.Recipe {
	archive := func(arch, sum string) npm.Archive {
		return npm.Archive{Path: "@github/copilot-linux-" + arch + "/-/copilot-linux-" + arch + "-" + Version + ".tgz", Sum: sum, Dir: "package"}
	}
	env := npm.Env()
	env["COPILOT_AUTO_UPDATE"], env["COPILOT_PKG_CACHE_HOME"] = "false", agentcli.ProgramDir
	return agentcli.Recipe{
		Image: npm.Image, User: "1000:1000", Home: home, Version: Version,
		Install: npm.Install(map[string]npm.Archive{
			"x86_64":  archive("x64", "eb97d2292d486353d75a3a002d661d056a77507da820f98fcf6206c625a64b3e"),
			"aarch64": archive("arm64", "fec2dc1e1deb2b458bb5733632340fc64022cd9ef580f6a73a6dbaf777e488e4"),
		}) + wrapper,
		Program: "bin/copilot",
		Programs: map[string]string{
			"x86_64":  "9c9d0f5da86b2fae004fb4843912f356b22ec19cecb6ed80c7dc92d9b63910ea",
			"aarch64": "bc9bfe1c22a41e6ef4f71278f32a1680af5f12610cdc631eed4e87fd2e0cb194",
		},
		Path: "bin", Env: env,
		History: []string{
			data + "/session-state", data + "/session-store.db", data + "/session-store.db-wal", data + "/session-store.db-shm", data + "/logs",
		},
	}
}

var userCode = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4}\b`)

func (Adapter) SignIn() agentcli.SignIn {
	return agentcli.SignIn{
		Command: []string{signIn},
		Hosts:   []string{"github.com"},
		Code:    userCode,
		// The CLI has no status command, so the probe looks for a kept token by its name. Only the exit code comes out.
		Probe: []string{"grep", "-qs", `"token": *"`, config},
		Drop:  []string{"rm", "-f", "--", config},
	}
}

func (Adapter) ToolMeta() map[string]any { return nil }

type mcpServer struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Tools   []string          `json:"tools"`
	Timeout int64             `json:"timeout"`
	Defer   string            `json:"deferTools"`
}

func (Adapter) Turn(t agentcli.Turn) (agentcli.Command, error) {
	if t.Prompt == "" || t.MCP.URL == "" || t.MCP.Token == "" {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	conf, err := json.Marshal(map[string]any{"mcpServers": map[string]mcpServer{agentcli.ServerName: {
		Type: "http", URL: t.MCP.URL, Headers: map[string]string{"Authorization": "Bearer " + t.MCP.Token},
		Tools: []string{"*"}, Timeout: t.MCP.CallTimeout.Milliseconds(), Defer: "never",
	}}})
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	argv := []string{
		"sh", "-c", start, "copilot", t.Session, "--output-format", "json",
		"--available-tools", agentcli.ServerName, "--allow-tool", agentcli.ServerName,
		"--deny-tool", "shell", "--deny-tool", "write", "--deny-tool", "read", "--deny-tool", "url", "--disallow-temp-dir",
		"--disable-builtin-mcps", "--additional-mcp-config", "@" + path.Join(agentcli.InputDir, mcpFile),
		"--no-custom-instructions", "--no-ask-user", "--no-experimental", "--no-auto-update", "--no-color", "--log-level", "none",
		"--sync-session=off", "--disable-client-telemetry",
	}
	if t.Model != "" {
		argv = append(argv, "--model", t.Model)
	}
	return agentcli.Command{
		Argv: argv, Stdin: promptFile, Dir: neutral,
		Files: map[string][]byte{promptFile: []byte(t.Prompt), mcpFile: conf},
		Env: map[string]string{
			// No process at all can be started by the CLI, whatever asks for one.
			"COPILOT_ALLOW_PROCESS_SPAWN":          "0",
			"COPILOT_LARGE_OUTPUT_THRESHOLD_BYTES": "400000",
		},
	}, nil
}

func (Adapter) Decoder() agentcli.Decoder {
	return &decoder{open: map[string]bool{}, before: map[string]tokens{}, sent: map[string]int64{}}
}

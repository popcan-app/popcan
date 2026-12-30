// Package antigravity runs the official Antigravity CLI (agy), unmodified and signed in by the owner, as an external agent.
package antigravity

import (
	"encoding/json"
	"path"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	ID      = "antigravity"
	Version = "1.5.29"

	release = "https://storage.googleapis.com/antigravity-public/antigravity-cli/1.5.29-4984632496750592"
	image   = "node:22-bookworm-slim@sha256:bb1bfa8eeb0ecbb463fc52f1b689d147b73f53cc57ab6cf0d22eb27504e27070"
	home    = "/home/node"
	data    = ".gemini/antigravity-cli"
	roots   = "ca.pem"
	// maxAnswer is below the 10240 bytes from which on the CLI puts an answer into a file no rule opens.
	maxAnswer = 10_000

	// The release has SHA-512 of the archives, Popcan checks the program inside.
	sumARM = "7d562636369fb1106e2149c7dc20bfa63e4ef23a8e689acd3bd67aacc4a19e3b"
	sumX64 = "1cb441ddb6f4dd38e8c3a1e1bf1e11b9509da7a2deac5d1e9bba9de27111a608"

	promptFile   = "prompt.jsonl"
	settingsFile = "settings.json"
	mcpFile      = "mcp_config.json"
	hooksFile    = "hooks.json"
	guardFile    = "guard.js"
)

// The image has no downloader and no root certificates, so Node fetches the archive and writes its own list of them.
const install = `case "$(uname -m)" in
aarch64) file=linux-arm/cli_linux_arm64.tar.gz ;;
x86_64) file=linux-x64/cli_linux_x64.tar.gz ;;
*) exit 3 ;;
esac
export NODE_USE_ENV_PROXY=1
node -e 'require("fs").writeFileSync(process.env.HOME + "/` + roots + `", require("tls").rootCertificates.join("\n"))'
node -e 'fetch(process.argv[1]).then(async (r) => {
  if (!r.ok) process.exit(4)
  await require("stream/promises").pipeline(r.body, require("fs").createWriteStream("/tmp/agy.tar.gz"))
})' "` + release + `/$file"
mkdir -p "$HOME/bin"
tar -xzf /tmp/agy.tar.gz -C "$HOME/bin" antigravity
mv "$HOME/bin/antigravity" "$HOME/bin/agy"`

// closed adds what lies around the open folders to the deny rules, by name. What no rule names the CLI refuses by ending
// the turn, and then it may report any call that was under way as done.
const closed = `const fs = require("fs"), path = require("path")
const settings = JSON.parse(fs.readFileSync(process.argv[1], "utf8"))
const open = [process.argv[2]]
for (const rule of settings.permissions.allow) if (rule.startsWith("read_file(")) open.push(rule.slice(10, -1))
const around = (dir) => {
  for (const name of fs.readdirSync(dir)) {
    const p = path.join(dir, name)
    if (open.includes(p)) continue
    if (open.some((o) => o.startsWith(p + "/"))) around(p)
    else if (/^[\w.@+-]+$/.test(name)) settings.permissions.deny.push("read_file(" + p + ")", "write_file(" + p + ")")
  }
}
around("/")
console.log(JSON.stringify(settings))`

// guard answers the CLI before each call of a tool that takes a path, and of its own question, which would never reach
// the owner. It refuses what is not open; "ask" leaves the rest
// to the rules. When it fails the CLI goes on with the rules alone.
const guard = `const fs = require("fs"), path = require("path")
let name, args
const isOpen = () => {
  ({ name, args } = JSON.parse(fs.readFileSync(0, "utf8")).toolCall)
  const kind = name === "read_file" ? "read_file(" : "write_file("
  const { allow } = JSON.parse(fs.readFileSync(path.join(__dirname, "` + settingsFile + `"), "utf8")).permissions
  const open = allow.filter((rule) => rule.startsWith(kind)).map((rule) => rule.slice(kind.length, -1))
  if (name === "read_file") open.push("` + home + `/` + data + `/mcp")
  const p = path.resolve("` + projectDir + `", args.Path)
  return !["run_workflow", "ask_question"].includes(name) && open.some((dir) => p === dir || p.startsWith(dir + "/"))
}
let ok = false
try { ok = isOpen() } catch {}
const why = name === "ask_question" ? "Ask with ask_owner of Popcan." : "This is not open to you. Do not try another way to it."
console.log(JSON.stringify(ok ? { decision: "ask" } : { decision: "deny", reason: why }))
`

const hooks = `{"popcan":{"PreToolUse":[{"matcher":"read_file|write_file|edit_file|run_workflow|ask_question","hooks":[{"type":"command","command":"node ` + agentcli.InputDir + `/` + guardFile + `"}]}]}}
`

// The CLI reads MCP servers and hooks from its workspace only, so the run gets one in memory.
const start = `mkdir -p "$HOME/` + data + `/mcp" /tmp/work/.agents && cp "` + agentcli.InputDir + `/` + mcpFile + `" "` + agentcli.InputDir + `/` + hooksFile + `" /tmp/work/.agents/ && cd /tmp/work || exit 1
settings="$(node -e '` + closed + `' "` + agentcli.InputDir + `/` + settingsFile + `" "` + home + `/` + data + `/mcp")" || exit 1
exec agy --settings "$settings" "$@"`

type Adapter struct{}

func New() Adapter { return Adapter{} }

func (Adapter) Info() agentcli.Info {
	return agentcli.Info{
		ID: ID, Name: "Antigravity CLI", Vendor: "Google", TermsURL: "https://antigravity.google/terms",
		Models:       []string{"gemini-4-neon-high", "gemini-4-carbon-high", "gemini-3.8-flash-high", "gemini-3.1-pro-high"},
		Quick:        "gemini-3.8-flash-high",
		Answer:       maxAnswer,
		Capabilities: agentcli.Capabilities{Resume: true, Model: true, Files: true},
	}
}

func (Adapter) Recipe() agentcli.Recipe {
	return agentcli.Recipe{
		Image: image, User: "1000:1000", Home: home, Version: Version, Install: install,
		Program:  "bin/agy",
		Programs: map[string]string{"x86_64": sumX64, "aarch64": sumARM},
		Path:     "bin",
		Env:      map[string]string{"SSL_CERT_FILE": path.Join(agentcli.ProgramDir, roots)},
		History: []string{
			data + "/brain", data + "/conversations", data + "/implicit", data + "/knowledge", data + "/presence", data + "/log",
			data + "/cli.log", data + "/crashes", data + "/cache/last_conversations.json", data + "/conversation_summaries.db",
			data + "/conversation_summaries.db-wal", data + "/conversation_summaries.db-shm", data + "/jetbox_summaries_proto.pb",
		},
	}
}

func (Adapter) SignIn() agentcli.SignIn {
	return agentcli.SignIn{
		Command: []string{"agy", "login", "--no-browser"},
		Hosts:   []string{"accounts.google.com"},
		Probe:   []string{"agy", "login", "--status"},
	}
}

func (Adapter) ToolMeta() map[string]any { return nil }

type permissions struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

// rules leave the CLI Popcan's tools. What no rule names ends a run without a word, so the rest of the container is
// denied by name; the schemas of the tools below its data directory stay readable, it needs them for every call.
//
// In a run with files it may read and write below the workspace too. That folder never becomes one of the CLI's own
// project folders: from those it runs MCP servers and hooks, and it pastes any file their rules name into the prompt.
func rules(files bool) permissions {
	p := permissions{
		Allow: []string{"mcp(" + agentcli.ServerName + "/*)"},
		Deny:  []string{"command(*)", "read_url(*)", "execute_url(*)", "download_url(*)", "unsandboxed(*)"},
	}
	system := []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/media", "/mnt", "/opt", "/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/var"}
	if files {
		p.Allow = append(p.Allow, "read_file("+agentcli.WorkspaceDir+")", "write_file("+agentcli.WorkspaceDir+")", "read_file("+agentcli.PackagesDir+")")
		for _, dir := range append(system, "/home", agentcli.PackagesDir, path.Join(agentcli.WorkspaceDir, workspace.Generated)) {
			p.Deny = append(p.Deny, "write_file("+dir+")")
		}
	} else {
		p.Deny = append(p.Deny, "write_file(*)")
	}
	for _, dir := range append(system, home+"/.gemini/config", home+"/"+data+"/conversations", home+"/"+data+"/brain") {
		p.Deny = append(p.Deny, "read_file("+dir+")")
	}
	return p
}

func (Adapter) Turn(t agentcli.Turn) (agentcli.Command, error) {
	if t.Prompt == "" || t.MCP.URL == "" || t.MCP.Token == "" {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	files := map[string][]byte{hooksFile: []byte(hooks), guardFile: []byte(guard)}
	for name, v := range map[string]any{
		promptFile:   map[string]any{"event": "user", "message": map[string]string{"content": t.Prompt}},
		settingsFile: map[string]any{"permissions": rules(t.Workspace), "showFeedbackSurvey": false},
		mcpFile: map[string]any{"mcpServers": map[string]any{agentcli.ServerName: map[string]any{
			"serverUrl": t.MCP.URL, "headers": map[string]string{"Authorization": "Bearer " + t.MCP.Token},
			"timeoutSeconds": int64(t.MCP.CallTimeout.Seconds()),
		}}},
	} {
		b, err := json.Marshal(v)
		if err != nil {
			return agentcli.Command{}, agentcli.ErrTurn
		}
		files[name] = append(b, '\n')
	}
	argv := []string{
		"sh", "-c", start, "agy", "-p", "", "--input-format", "stream-json", "--output-format", "stream-json",
		"--disable-slash-commands",
	}
	if t.Model != "" {
		argv = append(argv, "--model", t.Model)
	}
	if t.Session != "" {
		argv = append(argv, "--conversation", t.Session)
	}
	return agentcli.Command{Argv: argv, Files: files, Stdin: promptFile, Env: map[string]string{}}, nil
}

func (Adapter) Decoder() agentcli.Decoder { return &decoder{steps: map[int64]*step{}} }

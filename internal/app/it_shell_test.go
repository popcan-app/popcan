//go:build it

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

// hub is a draft that several containers have a copy of.
type hub struct {
	mu    sync.Mutex
	files map[string]string
}

type hubCopy struct {
	h          *hub
	seen, next map[string]string
}

func (h *hub) get(p string) string { h.mu.Lock(); defer h.mu.Unlock(); return h.files[p] }

func (h *hub) all() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for p := range h.files {
		out = append(out, p)
	}
	return out
}

func (c *hubCopy) Open(context.Context) ([]workspace.File, error) {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	c.seen = maps.Clone(c.h.files)
	var out []workspace.File
	for p, text := range c.seen {
		out = append(out, workspace.File{Path: p, Text: text, ReadOnly: virtual(p)})
	}
	return out, nil
}

func virtual(p string) bool {
	return p == workspace.Guide || p == "tsconfig.json" || strings.HasPrefix(p, workspace.Generated+"/")
}

func (c *hubCopy) Take(_ context.Context, got workspace.Listing, skip func(string) bool) (workspace.Changes, error) {
	c.h.mu.Lock()
	defer c.h.mu.Unlock()
	var ch workspace.Changes
	for p, text := range got.Files {
		if was, had := c.seen[p]; skip(p) || had && was == text {
			continue
		}
		if err := workspace.CheckPath(p); err != nil {
			ch.Refused = append(ch.Refused, err.Error())
			continue
		}
		c.h.files[p] = text
	}
	for p := range c.seen {
		_, there := got.Files[p]
		if _, odd := got.Refused[p]; !there && !odd && !virtual(p) && !skip(p) {
			delete(c.h.files, p)
		}
	}
	for p, why := range got.Refused {
		ch.Refused = append(ch.Refused, p+" "+why)
	}
	for p, text := range c.h.files {
		if have, there := got.Files[p]; !there || have != text {
			ch.Put = append(ch.Put, workspace.File{Path: p, Text: text, ReadOnly: virtual(p)})
		}
	}
	for p := range got.Files {
		if _, ok := c.h.files[p]; !ok {
			ch.Remove = append(ch.Remove, p)
		}
	}
	for p := range got.Refused {
		if _, ok := c.h.files[p]; !ok {
			ch.Remove = append(ch.Remove, p)
		}
	}
	c.next = maps.Clone(c.h.files)
	return ch, nil
}

func (c *hubCopy) Pushed() { c.seen = c.next }

// idleCLI is a CLI that does nothing, so that the test plays its part.
type idleCLI struct {
	fake.Adapter
	image string
	mcp   chan agentcli.MCP
}

func (a idleCLI) Info() agentcli.Info {
	i := a.Adapter.Info()
	i.ID, i.Network = "idle", agentcli.Network{Install: agentcli.Hosts{"install.example"}, Run: agentcli.Hosts{"vendor.example"}}
	return i
}

func (a idleCLI) Recipe() agentcli.Recipe {
	const empty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	return agentcli.Recipe{
		Image: a.image, User: "1000:1000", Home: "/home/bun", Version: "1", Install: `mkdir -p "$HOME/bin" && touch "$HOME/bin/idle"`,
		Program: "bin/idle", Programs: map[string]string{"x86_64": empty, "aarch64": empty}, Path: "bin",
	}
}

func (idleCLI) SignIn() agentcli.SignIn { return agentcli.SignIn{Probe: []string{"true"}} }

func (a idleCLI) Turn(t agentcli.Turn) (agentcli.Command, error) {
	a.mcp <- t.MCP
	return agentcli.Command{Argv: []string{"sleep", "3600"}}, nil
}

type shellBench struct {
	t   *testing.T
	d   *hub
	mcp *sdk.ClientSession
	cli string
	end func() error
}

func itShellImage(t *testing.T) string {
	t.Helper()
	if os.Getenv("POPCAN_IT_AGENTS") == "" {
		t.Skip("set POPCAN_IT_AGENTS=1; it needs Docker, the docker CLI and the internet")
	}
	if v := os.Getenv("POPCAN_IT_SHELL_IMAGE"); v != "" {
		return v
	}
	return settings.ShellImage
}

func itShell(t *testing.T, files map[string]string) *shellBench {
	t.Helper()
	image := itShellImage(t)
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	a := idleCLI{fake.New(), image, make(chan agentcli.MCP, 1)}
	h := host.New(host.Options{
		Registry: agentcli.Registry{a}, ShellImage: image,
		Runtime: docker.NewAgents("it-shell", func(context.Context) docker.Config {
			return docker.Config{Socket: "unix:///var/run/docker.sock", Self: self}
		}),
		Gateway: gateway.New(gateway.Options{Allow: publicOnly(net.InterfaceAddrs, func() ([]netip.Prefix, error) { return nil, nil })}),
		Log:     slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	t.Cleanup(func() {
		_ = h.Reset(context.Background())
		_ = h.Close()
	})
	if err := h.Enable("idle"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "ready", 3*time.Minute, func() bool { return h.Ready(t.Context(), "idle") == nil })
	b := &shellBench{t: t, d: &hub{files: map[string]string{
		workspace.Guide: "guide", "package.json": "", "shared/a.ts": "export const a = 1\n", "widgets/w/package.json": `{"dependencies":{"zod":"4.0.0"}}`,
	}}}
	maps.Copy(b.d.files, files)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- h.Run(ctx, "idle", host.Turn{Prompt: "x", Files: &hubCopy{h: b.d}, Shell: &host.Shell{Files: &hubCopy{h: b.d}}}, noAgentTools{}, func(agentcli.Event) error { return nil })
	}()
	m := <-a.mcp
	client := sdk.NewClient(&sdk.Implementation{Name: "it", Version: "1"}, nil)
	s, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: m.URL, HTTPClient: &http.Client{Transport: runToken(m.Token)}, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.mcp = s
	b.end = sync.OnceValue(func() error { cancel(); return <-done })
	t.Cleanup(func() { _ = b.end() })
	eventually(t, "the CLI's container", time.Minute, func() bool {
		b.cli = strings.TrimSpace(dockerOut(t, "ps", "-q", "--filter", "label=app.popcan.agent.role=run", "--filter", "label=app.popcan.agent.owner=it-shell"))
		return b.cli != ""
	})
	return b
}

// runToken signs requests in, on a transport of its own: the tests' default one stays on loopback.
type runToken string

var agentsTransport = &http.Transport{}

func (k runToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return agentsTransport.RoundTrip(r)
}

type noAgentTools struct{}

func (noAgentTools) Tools() []toolbox.Tool { return nil }

func (noAgentTools) Call(context.Context, string, json.RawMessage) (toolbox.Result, bool) {
	return toolbox.Result{}, true
}

func (b *shellBench) container() string {
	return strings.TrimSpace(dockerOut(b.t, "ps", "-aq", "--filter", "label=app.popcan.agent.role=shell", "--filter", "label=app.popcan.agent.owner=it-shell"))
}

func (b *shellBench) try(ctx context.Context, command string, more ...any) (string, bool, error) {
	args := map[string]any{"command": command}
	for i := 0; i+1 < len(more); i += 2 {
		args[more[i].(string)] = more[i+1]
	}
	r, err := b.mcp.CallTool(ctx, &sdk.CallToolParams{Name: host.ShellTool, Arguments: args})
	if err != nil {
		return "", true, err
	}
	return r.Content[0].(*sdk.TextContent).Text, r.IsError, nil
}

func (b *shellBench) sh(command string, more ...any) string {
	b.t.Helper()
	began := time.Now()
	text, failed, err := b.try(b.t.Context(), command, more...)
	if err != nil {
		b.t.Fatal(command, err)
	}
	b.t.Logf("$ %.200s\n%.1500s\n(failed %v, %s)", command, text, failed, time.Since(began).Round(time.Millisecond))
	return text
}

func (b *shellBench) want(command string, parts ...string) {
	b.t.Helper()
	got := b.sh(command)
	for _, p := range parts {
		if !strings.Contains(got, p) {
			b.t.Errorf("no %q after %q", p, command)
		}
	}
}

func (b *shellBench) inCLI(script string) string {
	b.t.Helper()
	return dockerOut(b.t, "exec", "-u", "1000:1000", b.cli, "sh", "-c", script)
}

// lowestFree watches the engine's disk from a container of its own, until what it answers is called.
func (b *shellBench) lowestFree() func() (first, low int64) {
	b.t.Helper()
	id := strings.TrimSpace(dockerOut(b.t, "run", "-d", "--rm", "-v", "/seen", itShellImage(b.t), "bun", "-e", `
import { existsSync, statfsSync, writeFileSync } from "node:fs"
const free = () => { const s = statfsSync("/seen"); return s.bavail * s.bsize }
const first = free()
let low = first
writeFileSync("/tmp/ready", "")
while (!existsSync("/tmp/stop")) {
  low = Math.min(low, free())
  Bun.sleepSync(5)
}
writeFileSync("/tmp/seen", first + " " + low)
Bun.sleepSync(600_000)`))
	dockerOut(b.t, "exec", id, "sh", "-c", "until [ -e /tmp/ready ]; do sleep 0.1; done")
	return func() (first, low int64) {
		out := dockerOut(b.t, "exec", id, "sh", "-c", "touch /tmp/stop; until [ -s /tmp/seen ]; do sleep 0.1; done; cat /tmp/seen")
		dockerOut(b.t, "rm", "-f", "-v", id)
		if _, err := fmt.Sscan(out, &first, &low); err != nil {
			b.t.Fatal(out, err)
		}
		return first, low
	}
}

func TestITShellWorks(t *testing.T) {
	b := itShell(t, map[string]string{"tsconfig.json": skills.WorkspaceTSConfig, ".popcan/popcan.d.ts": skills.Declarations})
	b.want("cat a.ts; echo x > scratch", "No such file", "[exit code 0")
	b.want("cd shared && cat a.ts; echo 'export const b = 2' > b.ts; id -u", "export const a = 1", "1000", "[exit code 0")
	if got := b.inCLI("cat /workspace/shared/b.ts"); got != "export const b = 2\n" || b.d.get("shared/b.ts") != got {
		t.Error("the CLI does not see what the shell wrote", got)
	}
	b.inCLI("echo 'export const c: number = \"x\"' > /workspace/shared/c.ts; rm /workspace/shared/a.ts")
	b.want("ls shared; tsc -p /workspace", "b.ts\nc.ts", "shared/c.ts(1,14): error TS2322", "[exit code 1")
	b.want("rm shared/c.ts; bunx tsc -p . && bun -e 'console.log(6*7)'", "42", "[exit code 0")
	b.want("python3 -c 'print(6*7)'", "There is no Python here", "[exit code 127")

	b.want("cd widgets/w && npm install && ls -a", "node_modules", "bun.lock", "/packages")
	b.want("bun add --cwd widgets/w is-odd; cat widgets/w/package.json; cat widgets/w/node_modules/is-odd/package.json | head -3", `"is-odd": "3.0.1"`, "[exit code 0")
	b.want("cd / && cd /workspace && bun add is-even && ls", "node_modules")
	if got := b.inCLI("cat /packages/widgets/w/node_modules/zod/package.json /packages/node_modules/is-even/package.json"); !strings.Contains(got, `"4.0.0"`) || !strings.Contains(got, "is-even") {
		t.Error("the CLI does not see the packages", got)
	}
	if got := b.inCLI("find /packages /workspace ! -type f ! -type d; find /packages ! -user 0; touch /packages/x 2>/dev/null && echo written; find /workspace -name node_modules; true"); got != "" {
		t.Error("the CLI's folders have what they must not", got)
	}
	for _, p := range b.d.all() {
		if strings.Contains(p, "node_modules") || strings.Contains(p, "bun.lock") || p == "scratch" {
			t.Error("in the draft: ", p)
		}
	}
	b.want("rm -rf node_modules widgets/w/node_modules", "[exit code 0")
	if got := b.inCLI("ls /packages"); got != "" {
		t.Error("removed packages stay", got)
	}
	b.want("mkdir -p .x/node_modules/a && echo 1 > .x/node_modules/a/i.js", agentcli.PackagesDir)
	if got := b.inCLI("cat /packages/.x/node_modules/a/i.js"); got != "1\n" {
		t.Error("packages below a dot folder are not there", got)
	}
	b.want("rm -rf .x", "[exit code 0")
	if got := b.inCLI("ls -A /packages"); got != "" {
		t.Error("removed packages below a dot folder stay", got)
	}
	b.want("bun add react-email@4.0.0 webpack eslint", "packages installed", "[exit code 0")
	b.want("cat /etc/popcan/.bunfig.toml", "minimumReleaseAge = 604800", "ignoreScripts = true")
}

func TestITShellIsClosed(t *testing.T) {
	b := itShell(t, nil)
	dockerOut(t, "exec", "-u", "1000:1000", b.cli, "sh", "-c", "mkdir -p ~/.claude && echo "+signInMark+" > ~/.claude/.credentials.json")
	env := b.sh("env; cat /proc/1/environ; ls -la / /home /run /opt; mount | grep -v ' /proc\\| /sys'; id")
	mcpURL := "/mcp"
	for _, bad := range []string{signInMark, mcpURL, "vendor.example", "/opt/agent", "/run/popcan", ".claude"} {
		if strings.Contains(env, bad) {
			t.Errorf("the shell knows %s", bad)
		}
	}
	var spec []struct {
		Config struct {
			User string
			Env  []string
		}
		Mounts     []struct{ Type, Destination, Name string }
		HostConfig struct {
			ReadonlyRootfs, Privileged    bool
			CapAdd                        []string
			Memory, MemorySwap, PidsLimit int64
		}
		NetworkSettings struct{ Networks map[string]any }
	}
	if err := json.Unmarshal([]byte(dockerOut(t, "inspect", b.container())), &spec); err != nil {
		t.Fatal(err)
	}
	s := spec[0]
	if hc := s.HostConfig; !hc.ReadonlyRootfs || hc.Privileged || len(hc.CapAdd) != 0 || hc.Memory == 0 || hc.Memory != hc.MemorySwap || hc.PidsLimit == 0 {
		t.Errorf("%+v", hc)
	}
	if _, ok := s.NetworkSettings.Networks[docker.AgentsNetwork]; !ok || len(s.NetworkSettings.Networks) != 1 {
		t.Errorf("%+v", s.NetworkSettings)
	}
	// Docker answers CapDrop as it was asked for, Podman with every capability by name. The kernel says what holds.
	const closed = "CapInh:0 CapPrm:0 CapEff:0 CapBnd:0 CapAmb:0 NoNewPrivs:1 Seccomp:2"
	for _, id := range []string{b.container(), b.cli} {
		for _, pid := range []string{"1", "self"} {
			got := dockerOut(t, "exec", "-u", "0:0", id, "sh", "-c", "sed -nE 's/^(Cap[A-Z][a-z]+|NoNewPrivs|Seccomp):[[:space:]]*0*([0-9a-f]+)$/\\1:\\2/p' /proc/"+pid+"/status")
			if got = strings.Join(strings.Fields(got), " "); got != closed {
				t.Errorf("process %s of %s may do more than it should: %s", pid, id, got)
			}
		}
	}
	for _, m := range s.Mounts {
		if m.Type != "volume" || len(m.Name) != 64 || m.Destination != "/workspace" && m.Destination != "/home/bun" {
			t.Errorf("%+v", m)
		}
	}

	got := b.sh(`cat > /tmp/ask.ts <<'P'
import { lookup } from "node:dns/promises"
for (const url of process.argv.slice(2)) {
  try {
    const r = await fetch(url, { signal: AbortSignal.timeout(8000) })
    console.log(url, r.ok ? "ANSWER" : "NO", r.status)
  } catch (e) {
    console.log(url, "NO", String(e).slice(0, 80))
  }
}
console.log("DNS", await lookup("example.com").then((a) => a.address, () => "NO"))
P
proxy=$HTTPS_PROXY
bun /tmp/ask.ts https://registry.npmjs.org/zod/latest https://example.com/
env -u HTTPS_PROXY -u https_proxy bun /tmp/ask.ts https://example.com/ https://1.1.1.1/ "http://${proxy#*@}/mcp"`)
	for _, line := range []string{"https://registry.npmjs.org/zod/latest ANSWER 200", "https://example.com/ NO", "https://1.1.1.1/ NO", "/mcp NO 401", "DNS NO"} {
		if !strings.Contains(got, line) {
			t.Errorf("not %q", line)
		}
	}
	if strings.Count(got, "ANSWER") != 1 {
		t.Error("it reaches more than the registry")
	}

	got = b.sh(`bun run - <<'P'
import net from "node:net"
import tls from "node:tls"
const proxy = new URL(process.env.HTTPS_PROXY)
const auth = Buffer.from(proxy.username + ":" + proxy.password).toString("base64")
const ask = (name, host) =>
  new Promise((done) => {
    let how = "CLOSED"
    const end = () => {
      clearTimeout(late)
      console.log(name, host, how)
      done()
    }
    const late = setTimeout(() => {
      how = "NO ANSWER"
      end()
    }, 10000)
    const raw = net.connect(Number(proxy.port), proxy.hostname, () =>
      raw.write("CONNECT registry.npmjs.org:443 HTTP/1.1\r\nHost: registry.npmjs.org:443\r\nProxy-Authorization: Basic " + auth + "\r\n\r\n"),
    )
    raw.on("error", () => {})
    raw.once("data", (d) => {
      if (!String(d).includes(" 200 ")) how = "NO TUNNEL"
      const c = tls.connect({ socket: raw, servername: name, rejectUnauthorized: false }, () =>
        c.write("GET / HTTP/1.1\r\nHost: " + host + "\r\nConnection: close\r\n\r\n"),
      )
      c.on("error", () => {})
      c.once("data", (d) => {
        how = "STATUS " + String(d).split(" ")[1]
        c.destroy()
      })
      c.once("close", end)
    })
  })
for (const host of ["registry.npmjs.org", "www.cloudflare.com", "unpkg.com"]) await ask(host, host)
await ask("registry.npmjs.org", "www.cloudflare.com")
await ask(undefined, "www.cloudflare.com")
P`)
	for _, line := range []string{
		"registry.npmjs.org registry.npmjs.org STATUS 200", "www.cloudflare.com www.cloudflare.com CLOSED", "unpkg.com unpkg.com CLOSED",
		"registry.npmjs.org www.cloudflare.com STATUS 403", "undefined www.cloudflare.com CLOSED",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("not %q", line)
		}
	}

	got = b.sh(`cd shared
ln -s /home/bun/.claude/.credentials.json link.ts
ln -s /home/bun home
ln -s / root
ln -sf /home/bun/.claude/.credentials.json a.ts
mkfifo pipe
mkdir -p ../node_modules/evil && cd ../node_modules/evil
ln -s /home/bun/.claude/.credentials.json index.js
ln -s /home/bun/.claude home
echo '{}' > package.json
ln package.json hard.json`)
	leaks := b.inCLI(`find /workspace /packages ! -type f ! -type d; cat /workspace/shared/link.ts /workspace/shared/home/.claude/.credentials.json /workspace/shared/a.ts /packages/node_modules/evil/index.js /packages/node_modules/evil/home/.credentials.json 2>/dev/null; ls /packages/node_modules/evil`)
	if strings.Contains(leaks, signInMark) || leaks != "export const a = 1\nhard.json\npackage.json\n" {
		t.Errorf("a link of the shell reached the CLI: %q (%s)", leaks, got)
	}
	b.want("rm -rf shared && ln -s /home/bun shared", "exit code 0")
	if leaks := b.inCLI("ls -la /workspace /workspace/shared"); strings.Contains(leaks, "->") || strings.Contains(leaks, ".claude") {
		t.Error("a folder became a link", leaks)
	}

	for _, cwd := range []string{"/", "/home/bun", "../..", "/workspace/../etc"} {
		if got := b.sh("pwd", "cwd", cwd); !strings.Contains(got, "cwd must be") {
			t.Error("it ran in", cwd)
		}
	}
	b.want("rm -rf /workspace/* /workspace/.[a-z]*; ls -A /workspace", "AGENTS.md")
	b.want("cat AGENTS.md", "guide", "exit code 0")
}

func TestITShellHoldsItsLimits(t *testing.T) {
	b := itShell(t, nil)
	b.want("(sleep 300; touch /workspace/shared/late.ts) & disown; setsid nohup sleep 301 >/dev/null 2>&1 & echo started", "started")
	b.want("ps -o pid,user,args | grep -c '[s]leep 30[01]'", "0\n[exit code 1")
	b.want(`cat > /tmp/fork.sh <<'P'
printf x >> /tmp/ticks
sh /tmp/fork.sh &
P
nohup sh /tmp/fork.sh >/dev/null 2>&1 &
sleep 1; test -s /tmp/ticks && echo forking`, "forking\n[exit code 0")
	b.want(`size() { stat -c %s /tmp/ticks 2>/dev/null; }; was=$(size); sleep 1; [ "$(size)" = "$was" ] && echo quiet`, "quiet\n[exit code 0")

	began := time.Now()
	if got := b.sh("echo before; echo x > shared/kept.ts; sleep 100", "timeout", 2); !strings.Contains(got, "stopped after 2 s") || !strings.Contains(got, "before") || time.Since(began) > 30*time.Second {
		t.Error("the timeout does not hold")
	}
	if b.d.get("shared/kept.ts") != "x\n" {
		t.Error("what a command wrote before its timeout is lost")
	}
	if got := b.sh("yes flood", "timeout", 60); !strings.Contains(got, "printed over") || len(got) > 64<<10 {
		t.Error("the flood does not end", len(got))
	}
	b.want("seq 1 100000", "\n1\n"[1:], "bytes left out", "100000\n[exit code 0")
	b.sh(":(){ :|:& };:; sleep 3; echo survived", "timeout", 15)
	b.want("echo alive", "alive\n[exit code 0")
	b.sh("bun -e 'const all = []; for (let i = 0; i < 128; i++) all.push(new Uint8Array(64 << 20).fill(1)); console.log(all.length)'")
	b.want("echo alive", "alive\n[exit code 0")

	b.want(`fallocate -l 268435456 ~/a 2>&1
taken=0
for i in $(seq 400); do fallocate -l 268435456 ~/a$i 2>/dev/null && taken=$((taken+1)); done
echo "taken $taken"`, "ot supported", "taken 0\n[exit code 0")
	before := b.container()
	lowest := b.lowestFree()
	if got := b.sh(`for p in $(seq 64); do
	(for i in $(seq 1000); do dd if=/dev/zero of="$HOME/w$p-$i" bs=1M count=200 2>/dev/null || exit; done) &
done
wait`, "timeout", 300); !strings.Contains(got, "The shell has stopped") {
		t.Error("many writers fill the disk")
	}
	if first, low := lowest(); first-low > 4<<30 || low < 1<<30 {
		t.Errorf("the watch let %d MiB go and left %d", (first-low)>>20, low>>20)
	} else {
		t.Logf("%d MiB went, %d were left", (first-low)>>20, low>>20)
	}
	b.want("echo alive", "alive")
	if after := b.container(); after == before {
		t.Error("the stopped shell stays")
	}

	before = b.container()
	got := b.sh("i=0; while [ $i -lt 40 ]; do head -c 200000000 /dev/urandom > ~/f$i || exit 9; i=$((i+1)); done", "timeout", 120)
	if !strings.Contains(got, "The shell has stopped") {
		t.Error("the disk can be filled")
	}
	b.want("echo alive; ls ~", "alive")
	if after := b.container(); after == before || strings.Contains(after, "\n") {
		t.Error("the stopped shell stays", before, after)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, _, err := b.try(ctx, "sleep 200")
	if err == nil {
		t.Error("a cancelled call answers")
	}
	go func() { _, _, _ = b.try(t.Context(), "sleep 200") }()
	time.Sleep(3 * time.Second)
	began = time.Now()
	_ = b.end()
	if left := b.container(); left != "" || time.Since(began) > 40*time.Second {
		t.Error("the run's end leaves its shell", left, time.Since(began))
	}
	if left := dockerOut(t, "volume", "ls", "-q", "--filter", "label=com.docker.volume.anonymous", "--filter", "label=app.popcan.agent.role=shell"); left != "" {
		t.Error(left)
	}
}

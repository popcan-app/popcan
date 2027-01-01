// Package fake is an external agent without a container: a Go function plays the CLI, against the real MCP endpoint.
package fake

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const ID = "fake"

// Answer is the longest answer it passes on.
const Answer = 10_000

type Adapter struct {
	Caps    agentcli.Capabilities
	Network agentcli.Network
	// Device makes it a CLI that prints the code of its sign-in.
	Device bool
	// Quick, Replies and OwnerOnly are Quick, QuickReplies and OwnerOnly of its Info.
	Quick     string
	Replies   bool
	OwnerOnly bool
}

func New() Adapter {
	return Adapter{Caps: agentcli.Capabilities{Resume: true, Model: true, SystemPrompt: true, Files: true}}
}

func (a Adapter) Info() agentcli.Info {
	return agentcli.Info{ID: ID, Name: "Fake agent", Vendor: "Popcan", TermsURL: "https://example.com/terms", Models: []string{"one"}, Quick: a.Quick, QuickReplies: a.Replies, OwnerOnly: a.OwnerOnly, Network: a.Network, Capabilities: a.Caps, Answer: Answer}
}

func (Adapter) Recipe() agentcli.Recipe {
	sum := strings.Repeat("ab", 32)
	return agentcli.Recipe{
		Image: "example.com/fake@sha256:" + sum, User: "1000:1000", Home: "/home/fake", Version: "1.0.0", Install: "true",
		Program: "bin/fake", Programs: map[string]string{"x86_64": sum, "aarch64": sum}, Path: "bin", History: []string{"history"},
	}
}

func (a Adapter) SignIn() agentcli.SignIn {
	s := agentcli.SignIn{Command: []string{"fake", "login"}, Hosts: []string{"example.com"}, Probe: []string{"fake", "status"}}
	if a.Device {
		s.Code, s.Drop = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4}\b`), []string{"drop"}
	}
	return s
}

func (Adapter) ToolMeta() map[string]any { return nil }

func (a Adapter) Turn(t agentcli.Turn) (agentcli.Command, error) {
	if t.Prompt == "" || t.MCP.Token == "" {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	b, err := json.Marshal(t)
	if err != nil {
		return agentcli.Command{}, agentcli.ErrTurn
	}
	if t.Workspace && a.Caps.Files {
		return agentcli.Command{Argv: []string{"fake", "run"}, Files: map[string][]byte{"turn.json": b, "folder": []byte(agentcli.WorkspaceDir)}, Stdin: "turn.json"}, nil
	}
	return agentcli.Command{Argv: []string{"fake", "run"}, Files: map[string][]byte{"turn.json": b}, Stdin: "turn.json"}, nil
}

func (Adapter) Decoder() agentcli.Decoder { return decoder{} }

type line struct {
	Type   string          `json:"type"`
	ID     string          `json:"id,omitempty"`
	Name   string          `json:"name,omitempty"`
	Text   string          `json:"text,omitempty"`
	Model  string          `json:"model,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	Failed bool            `json:"failed,omitempty"`
	In     int64           `json:"in,omitempty"`
	Out    int64           `json:"out,omitempty"`
	Cached int64           `json:"cached,omitempty"`
	Reset  int64           `json:"reset,omitempty"`
	File   string          `json:"file,omitempty"`
	Writes bool            `json:"writes,omitempty"`
}

type decoder struct{}

func (decoder) Line(raw []byte) []agentcli.Event {
	var l line
	if json.Unmarshal(raw, &l) != nil {
		return nil
	}
	switch l.Type {
	case "session":
		return []agentcli.Event{agentcli.Session{ID: l.ID}}
	case "text":
		return []agentcli.Event{agentcli.Text{Text: l.Text}}
	case "use":
		return []agentcli.Event{agentcli.ToolUse{ID: l.ID, Name: l.Name, Input: l.Input, File: l.File, Writes: l.Writes}}
	case "result":
		return []agentcli.Event{agentcli.ToolResult{ID: l.ID, Text: l.Text, Failed: l.Failed}}
	case "usage":
		return []agentcli.Event{agentcli.Usage{Model: l.Model, Calls: 1, Input: l.In, Output: l.Out, Cached: l.Cached}}
	case "limited":
		e := agentcli.Limited{}
		if l.Reset > 0 {
			e.Reset = time.Unix(l.Reset, 0)
		}
		return []agentcli.Event{e}
	case "signed-out":
		return []agentcli.Event{agentcli.SignedOut{}}
	case "session-lost":
		return []agentcli.Event{agentcli.SessionLost{}}
	case "failed":
		return []agentcli.Event{agentcli.Failed{}}
	case "done":
		return []agentcli.Event{agentcli.Done{}}
	}
	return nil
}

// CLI is what a script sees of its run.
type CLI struct {
	// Tells changes what it passes on of an answer.
	Tells func(text string) string
	Turn  agentcli.Turn
	ctx   context.Context
	says  sync.Mutex
	out   io.Writer
	n     int
	mcp   *sdk.ClientSession
	// Disk is /workspace, nil in a run without one.
	Disk *Disk
}

func (c *CLI) Context() context.Context { return c.ctx }

func (c *CLI) emit(l line) {
	b, _ := json.Marshal(l)
	c.says.Lock()
	defer c.says.Unlock()
	_, _ = c.out.Write(append(b, '\n'))
}

func (c *CLI) Raw(s string)      { _, _ = io.WriteString(c.out, s) }
func (c *CLI) Session(id string) { c.emit(line{Type: "session", ID: id}) }
func (c *CLI) Say(text string)   { c.emit(line{Type: "text", Text: text}) }
func (c *CLI) Usage(in, out int64) {
	c.emit(line{Type: "usage", Model: "fake-model", In: in, Out: out})
}

// Cached is Usage with tokens from a cache, which in does not count.
func (c *CLI) Cached(in, cached, out int64) {
	c.emit(line{Type: "usage", Model: "fake-model", In: in, Cached: cached, Out: out})
}

// End writes one of done, failed, signed-out, session-lost and limited.
func (c *CLI) End(how string, reset int64) { c.emit(line{Type: how, Reset: reset}) }

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func Connect(ctx context.Context, m agentcli.MCP) (*sdk.ClientSession, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "fake", Version: "1"}, nil)
	return c.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: m.URL, HTTPClient: &http.Client{Transport: bearer(m.Token)}, MaxRetries: -1}, nil)
}

func (c *CLI) session() (*sdk.ClientSession, error) {
	if c.mcp == nil {
		s, err := Connect(c.ctx, c.Turn.MCP)
		if err != nil {
			return nil, err
		}
		c.mcp = s
	}
	return c.mcp, nil
}

func (c *CLI) Tools() []string {
	s, err := c.session()
	if err != nil {
		return nil
	}
	var out []string
	for t, err := range s.Tools(c.ctx, nil) {
		if err != nil {
			return out
		}
		out = append(out, t.Name)
	}
	slices.Sort(out)
	return out
}

// Use calls a tool the way a CLI does: it says so, calls it over MCP and says what came back.
func (c *CLI) Use(name, input string) (text string, failed bool) {
	c.n++
	id := "use-" + string(rune('a'+c.n))
	c.emit(line{Type: "use", ID: id, Name: name, Input: json.RawMessage(input)})
	s, err := c.session()
	if err == nil {
		var r *sdk.CallToolResult
		if r, err = s.CallTool(c.ctx, &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(input)}); err == nil {
			var b strings.Builder
			for _, x := range r.Content {
				if t, ok := x.(*sdk.TextContent); ok {
					b.WriteString(t.Text)
				}
			}
			text, failed = b.String(), r.IsError
		}
	}
	if err != nil {
		text, failed = err.Error(), true
	}
	if c.ctx.Err() == nil {
		told := text
		if c.Tells != nil {
			told = c.Tells(text)
		}
		c.emit(line{Type: "result", ID: id, Text: told, Failed: failed})
	}
	return text, failed
}

// Runtime keeps containers in memory. Script plays every run; the zero value says nothing and stops.
type Runtime struct {
	mu       sync.Mutex
	Script   func(c *CLI)
	SignedIn bool
	// InstallExit is the exit code of installs.
	InstallExit int
	Down        error
	Kept        map[string]agentcli.Container
	Volumes     map[string]bool
	Runs        []agentcli.Container
	Execs       [][]string
	Swept       [][]agentcli.Role
	// SignInPage is what a sign-in prints, and Code the code it takes.
	SignInPage, Code string
	// NoPages is how many sign-ins still end before they print anything.
	NoPages int
	// Approve answers a sign-in that takes no code: true when the owner typed it on the page.
	Approve chan bool
	// Shell plays the commands of a run's shell on its own copy of the files. An error ends the shell's container.
	Shell func(ctx context.Context, x agentcli.Exec, d *Disk, out io.Writer) (exit int, err error)
	// Left says that a process of a shell cannot be ended.
	Left bool
	// Shells are the containers of shells that were started.
	Shells  []agentcli.Container
	running int
	disks   map[string]*Disk
	// ShellDown keeps shells from starting, and Outputs are all commands of Output.
	ShellDown error
	Outputs   []agentcli.Exec
}

func (r *Runtime) Set(f func(r *Runtime)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(r)
}

func (r *Runtime) Running() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *Runtime) Addr(context.Context) (netip.Addr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return netip.MustParseAddr("127.0.0.1"), r.Down
}

func (r *Runtime) volumes(c agentcli.Container) {
	if r.Volumes == nil {
		r.Volumes = map[string]bool{}
	}
	for _, v := range []string{c.Program, c.Home} {
		if v != "" {
			r.Volumes[v] = true
		}
	}
}

func (r *Runtime) Keep(_ context.Context, c agentcli.Container) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Kept == nil {
		r.Kept = map[string]agentcli.Container{}
	}
	r.volumes(c)
	if c.Role == agentcli.RoleShell {
		r.Shells = append(r.Shells, c)
		if r.ShellDown != nil {
			return r.ShellDown
		}
		d := newDisk("1000:1000")
		d.open = true
		if err := d.extract(c.Workspace); err != nil {
			return err
		}
		if r.disks == nil {
			r.disks = map[string]*Disk{}
		}
		r.disks[c.Name] = d
	}
	r.Kept[c.Name] = c
	return r.Down
}

// Output knows the scripts of the host by what they run. Everything else in a shell is a command.
func (r *Runtime) Output(ctx context.Context, name string, x agentcli.Exec, out io.Writer) (int, error) {
	r.mu.Lock()
	d, shell, down, left := r.disks[name], r.Shell, r.Down, r.Left
	r.Outputs = append(r.Outputs, x)
	r.mu.Unlock()
	if d == nil || down != nil {
		return 0, agentcli.ErrTurn
	}
	script, argv := x.Argv[len(x.Argv)-1], x.Argv
	if path.Base(argv[0]) == "hold" {
		argv = argv[1:]
	}
	switch {
	case argv[0] == "rm":
		for _, p := range argv[3:] {
			d.remove(p)
		}
		return 0, nil
	case strings.Contains(script, "kill -9 -1"):
		if _, err := io.WriteString(out, map[bool]string{false: "0", true: "1"}[left]); err != nil {
			return 0, err
		}
		return 0, d.pack(out, func(p string) bool { return !installed(p) }, path.Base(agentcli.WorkspaceDir))
	case strings.Contains(script, "sha256sum"):
		sum := sha256.Sum256([]byte(strings.Join(slices.DeleteFunc(d.Files(), func(p string) bool { return !installed(p) }), "")))
		_, err := io.WriteString(out, hex.EncodeToString(sum[:])+"  -\n")
		return 0, err
	case strings.Contains(script, "tar --null"):
		return 0, d.pack(out, installed, ".")
	case strings.Contains(script, "find "+agentcli.PackagesDir+" "):
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.PackagesOpen {
			return 1, nil
		}
		d.packages = nil
		return 0, nil
	}
	if shell == nil {
		return 0, nil
	}
	code, err := shell(ctx, x, d, out)
	if err != nil {
		_ = r.Remove(ctx, name)
	}
	return code, err
}

func installed(p string) bool { return slices.Contains(strings.Split(p, "/"), "node_modules") }

func (r *Runtime) Fill(_ context.Context, name, dir string, files io.Reader) error {
	b, err := io.ReadAll(files)
	r.mu.Lock()
	d := r.disks[name]
	r.mu.Unlock()
	if err != nil || d == nil {
		return agentcli.ErrTurn
	}
	if dir != agentcli.PackagesDir {
		return d.extract(b)
	}
	all := newDisk("0:0")
	if err := all.extract(b); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.packages = all
	return nil
}

func (r *Runtime) Stamp(_ context.Context, name string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Kept[name].Stamp, r.Down
}

func (r *Runtime) Run(ctx context.Context, c agentcli.Container, out io.Writer) (int, error) {
	r.mu.Lock()
	r.volumes(c)
	r.Runs = append(r.Runs, c)
	script, exit, down := r.Script, r.InstallExit, r.Down
	r.running++
	r.mu.Unlock()
	defer r.Set(func(r *Runtime) { r.running-- })
	if down != nil || c.Role == agentcli.RoleInstall {
		return exit, down
	}
	if c.Role == agentcli.RoleSignIn {
		return r.signIn(ctx, c.Input, out)
	}
	cli := &CLI{ctx: ctx, out: out}
	if json.Unmarshal(c.Files["turn.json"], &cli.Turn) != nil {
		return 2, nil
	}
	if c.Workspace != nil {
		cli.Disk = newDisk(c.User)
		if err := cli.Disk.extract(c.Workspace); err != nil {
			return 0, err
		}
		r.Set(func(r *Runtime) {
			if r.disks == nil {
				r.disks = map[string]*Disk{}
			}
			r.disks[c.Name] = cli.Disk
		})
		defer func() {
			r.Set(func(r *Runtime) { delete(r.disks, c.Name) })
			c.After(bytes.NewReader(cli.Disk.archive()))
		}()
	}
	if script != nil {
		script(cli)
	}
	if cli.mcp != nil {
		_ = cli.mcp.Close()
	}
	return 0, ctx.Err()
}

func (r *Runtime) Exchange(_ context.Context, name string, swap func(files io.Reader) ([]byte, error)) error {
	r.mu.Lock()
	d, down := r.disks[name], r.Down
	r.mu.Unlock()
	if d == nil || down != nil {
		return agentcli.ErrTurn
	}
	back, err := swap(bytes.NewReader(d.archive()))
	if err != nil || len(back) == 0 {
		return err
	}
	return d.extract(back)
}

func (r *Runtime) signIn(ctx context.Context, in io.Reader, out io.Writer) (int, error) {
	var page, want string
	var approve chan bool
	r.Set(func(r *Runtime) {
		if page, want, approve = r.SignInPage, r.Code, r.Approve; r.NoPages > 0 {
			r.NoPages--
			page = ""
		}
	})
	if page == "" {
		return 1, nil
	}
	if approve != nil {
		_, _ = io.WriteString(out, page+"\n")
		select {
		case ok := <-approve:
			if !ok {
				return 1, nil
			}
			r.Set(func(r *Runtime) { r.SignedIn = true })
			return 0, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	_, _ = io.WriteString(out, page+"\nPaste the code > ")
	got := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(in).ReadString('\n')
		got <- strings.TrimSpace(s)
	}()
	select {
	case s := <-got:
		if s != want {
			return 1, nil
		}
		r.Set(func(r *Runtime) { r.SignedIn = true })
		return 0, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (r *Runtime) Exec(_ context.Context, name string, argv []string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Execs = append(r.Execs, argv)
	if d, ok := r.disks[name]; ok && slices.Equal(argv[:min(3, len(argv))], []string{"rm", "-f", "--"}) {
		for _, p := range argv[3:] {
			d.remove(p)
		}
		return 0, r.Down
	}
	if _, ok := r.Kept[name]; !ok || r.Down != nil {
		return 0, agentcli.ErrTurn
	}
	if argv[0] == "drop" {
		r.SignedIn = false
		return 0, nil
	}
	if path.Base(argv[0]) == "rm" || r.SignedIn {
		return 0, nil
	}
	return 1, nil
}

func (r *Runtime) Remove(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.Kept, name)
	delete(r.disks, name)
	return r.Down
}

func (r *Runtime) RemoveVolume(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.Volumes, name)
	return r.Down
}

func (r *Runtime) Sweep(_ context.Context, roles ...agentcli.Role) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Swept = append(r.Swept, roles)
	if len(roles) == 0 {
		clear(r.Kept)
		clear(r.Volumes)
	}
	return r.Down
}

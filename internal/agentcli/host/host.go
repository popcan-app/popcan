// Package host runs external agents: it installs their CLIs, keeps track of the sign-in and supervises runs.
package host

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/npm"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/workspace"
)

type State string

const (
	StateOff        State = "off"
	StateInstalling State = "installing"
	StateSignIn     State = "sign-in"
	StateReady      State = "ready"
	StateError      State = "error"
)

var (
	ErrUnknown     = errors.New("external agent: unknown agent")
	ErrNotReady    = errors.New("external agent: it is not installed yet")
	ErrSignedOut   = errors.New("external agent: it needs you to sign in")
	ErrLimited     = errors.New("external agent: the plan's limit is reached")
	ErrFailed      = errors.New("external agent: it stopped with an error")
	ErrSession     = errors.New("external agent: it no longer knows this conversation")
	ErrTooLong     = errors.New("external agent: the run took too long")
	ErrUnavailable = errors.New("external agent: Docker is not available")
	ErrNoSignIn    = errors.New("external agent: there is no sign-in to finish, start it again")
	ErrCode        = errors.New("external agent: the code was not accepted, start the sign-in again to get a new one")
)

// LimitedError is ErrLimited with the time the plan's limit resets, when the agent said it.
type LimitedError struct{ Reset time.Time }

func (*LimitedError) Error() string { return ErrLimited.Error() }
func (*LimitedError) Unwrap() error { return ErrLimited }

const (
	CallTimeout    = time.Hour
	installTimeout = 20 * time.Minute
	runTimeout     = 2 * time.Hour
	silenceTimeout = 30 * time.Minute
	probeTimeout   = 20 * time.Second
	probeWaiting   = 3 * time.Second
	probeReady     = 2 * time.Minute
	exitGrace      = 10 * time.Second
	maxReset       = 32 * 24 * time.Hour
)

type Status struct {
	State State
	// LimitUntil is when the plan's limit resets, 0 without a known limit.
	LimitUntil int64
	// SignInFailed means that the last sign-in with a code for the page ended without one.
	SignInFailed bool
}

type Options struct {
	Registry agentcli.Registry
	Runtime  agentcli.Runtime
	Gateway  *gateway.Server
	Now      func() time.Time
	Log      *slog.Logger
	Silence  time.Duration
	// Packages names the owner's npm registry, the one Bun uses in a run; npm.Registry when nil or empty.
	Packages func(context.Context) string
}

type Host struct {
	o    Options
	mu   sync.Mutex
	all  map[string]*agent
	base context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup
	once sync.Once
}

type agent struct {
	a       agentcli.Adapter
	setup   sync.Mutex
	probing sync.Mutex

	state   State
	on      bool
	limit   time.Time
	probed  time.Time
	cancel  context.CancelFunc
	waiting chan struct{}

	signing sync.Mutex
	signIn  *signIn
	refused bool
	// signed counts the sign-ins, so a run knows whether the one it began with is still there.
	signed int
}

func New(o Options) *Host {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Silence <= 0 {
		o.Silence = silenceTimeout
	}
	base, stop := context.WithCancel(context.Background())
	h := &Host{o: o, all: map[string]*agent{}, base: base, stop: stop}
	for _, a := range o.Registry {
		h.all[a.Info().ID] = &agent{a: a, state: StateOff}
	}
	return h
}

func (g *agent) ready() { g.state, g.refused = StateReady, false; g.signed++ }

func (h *Host) Registry() agentcli.Registry { return h.o.Registry }

// Start kills what a previous server left running and brings the enabled agents back.
func (h *Host) Start(enabled []string) {
	h.wg.Go(func() {
		h.sweep()
		for _, id := range enabled {
			_ = h.Enable(id)
		}
	})
}

func (h *Host) sweep() {
	h.once.Do(func() {
		if h.o.Runtime == nil {
			return
		}
		ctx, cancel := context.WithTimeout(h.base, time.Minute)
		defer cancel()
		if err := h.o.Runtime.Sweep(ctx, agentcli.RoleRun, agentcli.RoleInstall, agentcli.RoleSignIn); err != nil {
			h.o.Log.Debug("external agents: sweep failed", "err", err)
		}
	})
}

func (h *Host) Close() error {
	h.stop()
	h.wg.Wait()
	return h.o.Gateway.Close()
}

func (h *Host) find(id string) (*agent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	g, ok := h.all[id]
	if !ok {
		return nil, ErrUnknown
	}
	return g, nil
}

func HomeName(id string) string      { return "popcan-agent-" + id }
func homeVolume(id string) string    { return "popcan-agent-" + id + "-home" }
func programVolume(id string) string { return "popcan-agent-" + id + "-program" }

// SignInCommand does the same as SignIn from a terminal on the server.
func SignInCommand(a agentcli.Adapter) string {
	return "docker exec -it " + HomeName(a.Info().ID) + " " + strings.Join(a.SignIn().Command, " ")
}

// Enable installs an agent in the background, or installs it again after an error.
func (h *Host) Enable(id string) error {
	g, err := h.find(id)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if g.state == StateInstalling {
		return nil
	}
	ctx, cancel := context.WithTimeout(h.base, installTimeout)
	done := make(chan struct{})
	g.on, g.state, g.cancel, g.waiting = true, StateInstalling, cancel, done
	h.wg.Go(func() {
		defer close(done)
		defer cancel()
		h.sweep()
		g.setup.Lock()
		err := h.install(ctx, g)
		g.setup.Unlock()
		signedIn := err == nil && h.probe(ctx, g)
		h.mu.Lock()
		defer h.mu.Unlock()
		if !g.on {
			return
		}
		g.probed = h.o.Now()
		switch {
		case err != nil:
			g.state = StateError
			h.o.Log.Warn("external agent: install failed", "agent", id, "err", err)
		case signedIn:
			g.ready()
		default:
			g.state = StateSignIn
		}
	})
	return nil
}

func (h *Host) container(g *agent, role agentcli.Role) agentcli.Container {
	id, r := g.a.Info().ID, g.a.Recipe()
	hosts := g.a.Info().Network.Run
	if role == agentcli.RoleInstall {
		hosts = withHost(g.a.Info().Network.Install, npm.Registry)
	}
	proxy := h.o.Gateway.ProxyURL(hosts)
	env := map[string]string{"HOME": r.Home, "HTTPS_PROXY": proxy, "https_proxy": proxy}
	if u, err := url.Parse(h.o.Gateway.MCPURL()); err == nil {
		env["NO_PROXY"], env["no_proxy"] = u.Hostname(), u.Hostname()
	}
	maps.Copy(env, r.Env)
	c := agentcli.Container{Agent: id, Role: role, Image: r.Image, User: r.User, Env: env, Program: programVolume(id)}
	if role == agentcli.RoleInstall {
		c.Name, c.ProgramPath, c.ProgramWritable = HomeName(id)+"-install", r.Home, true
		return c
	}
	env["PATH"] = runPath(agentcli.ProgramDir, r)
	c.Name, c.ProgramPath, c.Home, c.HomePath = HomeName(id), agentcli.ProgramDir, homeVolume(id), r.Home
	return c
}

func recipeStamp(r agentcli.Recipe) string {
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(append(append(b, Shim...), bunInstall(Bun)...))
	return hex.EncodeToString(sum[:8])
}

// verify fails the install unless the program has the publisher's checksum for this machine.
func verify(r agentcli.Recipe) string {
	var b strings.Builder
	b.WriteString("set -e\n" + r.Install + "\n" + shimInstall() + bunInstall(Bun) + "case \"$(uname -m)\" in\n")
	for _, m := range slices.Sorted(maps.Keys(r.Programs)) {
		fmt.Fprintf(&b, "%s) sum=%s ;;\n", m, r.Programs[m])
	}
	fmt.Fprintf(&b, "*) exit 3 ;;\nesac\necho \"$sum  $HOME/%s\" | sha256sum -c -\n", r.Program)
	return b.String()
}

func (h *Host) install(ctx context.Context, g *agent) error {
	rt := h.o.Runtime
	if rt == nil {
		return ErrUnavailable
	}
	addr, err := rt.Addr(ctx)
	if err != nil {
		return ErrUnavailable
	}
	if err := h.o.Gateway.Listen(ctx, addr); err != nil {
		return err
	}
	r := g.a.Recipe()
	home := h.container(g, agentcli.RoleHome)
	home.Cmd, home.Stamp = []string{"sleep", "infinity"}, recipeStamp(r)
	stamp, err := rt.Stamp(ctx, home.Name)
	if err != nil {
		return ErrUnavailable
	}
	if stamp != home.Stamp {
		if err := rt.Remove(ctx, home.Name); err != nil {
			return err
		}
		if err := rt.RemoveVolume(ctx, home.Program); err != nil {
			return err
		}
		c := h.container(g, agentcli.RoleInstall)
		c.Cmd = []string{"sh", "-c", verify(r)}
		code, err := rt.Run(ctx, c, discard{})
		if err != nil {
			return err
		}
		if code != 0 {
			_ = rt.RemoveVolume(ctx, home.Program)
			return fmt.Errorf("%w: installer exit code %d", ErrFailed, code)
		}
	}
	if err := rt.Keep(ctx, home); err != nil {
		return err
	}
	if code, err := rt.Exec(ctx, home.Name, bunfigCopy(r)); err != nil || code != 0 {
		return fmt.Errorf("%w: the settings of Bun were not written", ErrFailed)
	}
	return nil
}

func (h *Host) registry(ctx context.Context) string {
	if h.o.Packages != nil {
		if v := h.o.Packages(ctx); v != "" {
			return v
		}
	}
	return "https://" + npm.Registry
}

// packages lets a run that edits modules reach the owner's registry, through Bun's settings and the way out.
func (h *Host) packages(ctx context.Context, g *agent, c *agentcli.Container) {
	reg := h.registry(ctx)
	name := registryHost(reg)
	if name == "" {
		return
	}
	proxy := h.o.Gateway.ProxyURL(withHost(g.a.Info().Network.Run, name))
	c.Env["HTTPS_PROXY"], c.Env["https_proxy"], c.Env["BUN_CONFIG_REGISTRY"] = proxy, proxy, reg
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func (h *Host) probe(ctx context.Context, g *agent) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	code, err := h.o.Runtime.Exec(ctx, HomeName(g.a.Info().ID), g.a.SignIn().Probe)
	return err == nil && code == 0
}

// Status asks the CLI whether it is signed in, at most every few seconds.
func (h *Host) Status(ctx context.Context, id string) Status {
	g, err := h.find(id)
	if err != nil {
		return Status{State: StateOff}
	}
	h.refresh(ctx, g, false)
	h.mu.Lock()
	defer h.mu.Unlock()
	st := Status{State: g.state, SignInFailed: g.refused && g.state == StateSignIn}
	if g.limit.After(h.o.Now()) {
		st.LimitUntil = g.limit.Unix()
	}
	return st
}

func (h *Host) refresh(ctx context.Context, g *agent, force bool) {
	g.probing.Lock()
	defer g.probing.Unlock()
	h.mu.Lock()
	age := h.o.Now().Sub(g.probed)
	due := g.state == StateSignIn && age >= probeWaiting || g.state == StateReady && age >= probeReady || force && (g.state == StateSignIn || g.state == StateReady)
	h.mu.Unlock()
	if !due {
		return
	}
	ok := h.probe(ctx, g)
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	g.probed = h.o.Now()
	switch {
	case g.state == StateSignIn && ok:
		g.ready()
	case g.state == StateReady && !ok:
		g.state = StateSignIn
	}
}

// Ready says why an agent cannot run now, and nil when it can.
func (h *Host) Ready(ctx context.Context, id string) error {
	switch h.Status(ctx, id).State {
	case StateReady:
		return nil
	case StateSignIn:
		return ErrSignedOut
	case StateError:
		return ErrFailed
	}
	return ErrNotReady
}

// Disable removes an agent's container and program, and its sign-in when dropSignIn is set.
func (h *Host) Disable(ctx context.Context, id string, dropSignIn bool) error {
	g, err := h.find(id)
	if err != nil {
		return err
	}
	h.mu.Lock()
	g.on = false
	cancel, waiting, open := g.cancel, g.waiting, g.signIn
	h.mu.Unlock()
	open.end()
	if cancel != nil {
		cancel()
	}
	if waiting != nil {
		select {
		case <-waiting:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	h.mu.Lock()
	g.state, g.limit, g.cancel, g.waiting, g.refused = StateOff, time.Time{}, nil, nil, false
	h.mu.Unlock()
	if h.o.Runtime == nil {
		return nil
	}
	g.setup.Lock()
	defer g.setup.Unlock()
	err = errors.Join(h.o.Runtime.Remove(ctx, HomeName(id)), h.o.Runtime.RemoveVolume(ctx, programVolume(id)))
	if dropSignIn {
		err = errors.Join(err, h.o.Runtime.RemoveVolume(ctx, homeVolume(id)))
	}
	return err
}

// Forget deletes the conversations the agents keep in their own homes.
func (h *Host) Forget(ctx context.Context) error {
	var errs []error
	for _, a := range h.o.Registry {
		g, _ := h.find(a.Info().ID)
		h.mu.Lock()
		on := g.state == StateReady || g.state == StateSignIn
		h.mu.Unlock()
		r := a.Recipe()
		if !on || len(r.History) == 0 {
			continue
		}
		argv := []string{"rm", "-rf", "--"}
		for _, d := range r.History {
			argv = append(argv, path.Join(r.Home, d))
		}
		if code, err := h.o.Runtime.Exec(ctx, HomeName(a.Info().ID), argv); err != nil || code != 0 {
			errs = append(errs, ErrUnavailable)
		}
	}
	return errors.Join(errs...)
}

// Reset removes everything, the sign-ins included.
func (h *Host) Reset(ctx context.Context) error {
	var errs []error
	for _, a := range h.o.Registry {
		id := a.Info().ID
		g, _ := h.find(id)
		h.mu.Lock()
		off := g.state == StateOff
		h.mu.Unlock()
		if !off {
			errs = append(errs, h.Disable(ctx, id, true))
		}
	}
	if h.o.Runtime != nil {
		errs = append(errs, h.o.Runtime.Sweep(ctx))
	}
	return errors.Join(errs...)
}

// Turn is one message to an agent.
type Turn struct {
	Prompt  string
	System  string
	Model   string
	Session string
	// Files gives the agent its draft in agentcli.WorkspaceDir; nil runs it without files.
	Files Files
}

// Run sends one message and passes the agent's events to emit. The container is gone when Run returns, and
// the token it used no longer works. An error from emit stops the run.
func (h *Host) Run(ctx context.Context, id string, t Turn, tools mcp.RunTools, emit func(agentcli.Event) error) error {
	g, err := h.find(id)
	if err != nil {
		return err
	}
	if err := h.Ready(ctx, id); err != nil {
		return err
	}
	h.mu.Lock()
	signed := g.signed
	h.mu.Unlock()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	defer context.AfterFunc(h.base, func() { stop(context.Canceled) })()
	defer time.AfterFunc(runTimeout, func() { stop(ErrTooLong) }).Stop()
	quiet := time.AfterFunc(h.o.Silence, func() { stop(ErrTooLong) })
	defer quiet.Stop()

	c := h.container(g, agentcli.RoleRun)
	c.Name += "-" + ids.New("run")
	var d *desk
	if t.Files != nil && g.a.Info().Capabilities.Files {
		if d, err = h.desk(ctx, &c, t.Files); err != nil {
			h.o.Log.Warn("external agent: it runs without files", "agent", id, "err", err)
		} else {
			tools = deskTools{tools, d}
			t.System += filesPrompt
			h.packages(ctx, g, &c)
		}
	}
	token, end := h.o.Gateway.Open(tools, g.a.ToolMeta())
	defer end()
	caps := g.a.Info().Capabilities
	at := agentcli.Turn{Prompt: t.Prompt, System: t.System, Workspace: d != nil, MCP: agentcli.MCP{URL: h.o.Gateway.MCPURL(), Token: token, CallTimeout: CallTimeout}}
	if !caps.SystemPrompt {
		at.Prompt, at.System = t.System+"\n\n"+t.Prompt, ""
	}
	if caps.Model {
		at.Model = t.Model
	}
	if caps.Resume {
		at.Session = t.Session
	}
	cmd, err := g.a.Turn(at)
	if err != nil {
		return ErrFailed
	}
	maps.Copy(c.Env, cmd.Env)
	c.Files, c.Dir = cmd.Files, cmd.Dir
	c.Cmd = cmd.Argv
	if cmd.Stdin != "" {
		c.Cmd = append([]string{"sh", "-c", `exec "$@" < "$0"`, path.Join(agentcli.InputDir, cmd.Stdin)}, cmd.Argv...)
	}
	dec := g.a.Decoder()
	var result, emitErr error
	var ended atomic.Bool
	finish := func(err error) {
		result = err
		ended.Store(true)
		time.AfterFunc(exitGrace, func() { stop(nil) })
	}
	out := &lines{max: MaxLine, total: MaxOutput, each: func(b []byte) {
		quiet.Reset(h.o.Silence)
		for _, ev := range dec.Line(b) {
			if emitErr != nil || ended.Load() {
				return
			}
			switch e := ev.(type) {
			case agentcli.Done:
				finish(nil)
			case agentcli.Failed:
				finish(ErrFailed)
			case agentcli.SessionLost:
				finish(ErrSession)
			case agentcli.SignedOut:
				finish(ErrSignedOut)
			case agentcli.Limited:
				finish(&LimitedError{Reset: h.limited(g, e.Reset)})
			case agentcli.NotKept:
			default:
				if d != nil {
					if err := d.event(ev); err != nil {
						h.o.Log.Warn("external agent: it was stopped, it changed or read a file outside the workspace", "agent", id)
						finish(ErrFailed)
						stop(ErrFailed)
						return
					}
				}
				if emitErr = emit(ev); emitErr != nil {
					stop(emitErr)
				}
			}
		}
	}}
	_, runErr := h.o.Runtime.Run(ctx, c, out)
	end()
	if d != nil {
		d.wg.Wait()
		d.mu.Lock()
		refused := d.told()
		d.mu.Unlock()
		if len(refused) > 0 {
			_ = emit(agentcli.NotKept{Files: refused})
		}
	}
	if emitErr != nil {
		return emitErr
	}
	if errors.Is(result, ErrSignedOut) {
		h.signedOut(ctx, g, signed)
	}
	if ended.Load() {
		if result == nil {
			h.mu.Lock()
			g.limit = time.Time{}
			h.mu.Unlock()
		}
		return result
	}
	if ctx.Err() != nil {
		return cmp.Or(context.Cause(ctx), ctx.Err())
	}
	if runErr != nil {
		h.o.Log.Debug("external agent: run failed", "agent", id, "err", runErr)
		return ErrUnavailable
	}
	return ErrFailed
}

// signedOut takes the vendor's word that a sign-in no longer works, unless the owner has signed in again since the run began.
func (h *Host) signedOut(ctx context.Context, g *agent, signed int) {
	g.probing.Lock()
	defer g.probing.Unlock()
	h.mu.Lock()
	old := g.state != StateReady || g.signed != signed
	h.mu.Unlock()
	if old {
		return
	}
	if drop := g.a.SignIn().Drop; len(drop) > 0 {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), probeTimeout)
		defer cancel()
		_, _ = h.o.Runtime.Exec(ctx, HomeName(g.a.Info().ID), drop)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if g.state == StateReady {
		g.state, g.probed = StateSignIn, h.o.Now()
	}
}

var errOutside = errors.New("external agent: a file outside the workspace")

// desk puts the draft's files into the container of a run.
func (h *Host) desk(ctx context.Context, c *agentcli.Container, files Files) (*desk, error) {
	all, err := files.Open(ctx)
	if err != nil {
		return nil, err
	}
	d := &desk{ctx: context.WithoutCancel(ctx), files: files, rt: h.o.Runtime, name: c.Name, log: h.o.Log, last: time.Now(), open: map[string]agentcli.ToolUse{}}
	d.uid, d.gid = ownerOf(c.User)
	if c.Workspace, err = workspace.Pack(all, workspace.Folders, d.uid, d.gid); err != nil {
		return nil, err
	}
	c.After = d.after
	return d, nil
}

func (h *Host) limited(g *agent, reset time.Time) time.Time {
	now := h.o.Now()
	if !reset.After(now) || reset.Sub(now) > maxReset {
		return time.Time{}
	}
	h.mu.Lock()
	g.limit = reset
	h.mu.Unlock()
	return reset
}

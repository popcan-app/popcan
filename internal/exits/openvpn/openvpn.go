package openvpn

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
)

const (
	DownAfter    = 120 * time.Second
	defaultTick  = 5 * time.Second
	probeTimeout = 5 * time.Second
	// silentAfter is how long packets of the apps may get no answer before the exit is probed.
	silentAfter = 15 * time.Second
	retryMax    = 5 * time.Minute
	stopGrace   = 5 * time.Second
	maxLine     = 4096
)

var (
	ErrNetwork = errors.New("openvpn: only tcp to an IP literal")
	ErrNoRoute = errors.New("openvpn: target unreachable through the exit")
	ErrNoProbe = exits.ErrNoProbe
)

var binaries = []string{"/usr/local/sbin/openvpn", "/usr/sbin/openvpn", "/usr/local/bin/openvpn", "/usr/bin/openvpn"}

type Options struct {
	Log       *slog.Logger
	Now       func() time.Time
	Binary    string
	Dir       string
	Self      string
	DownAfter time.Duration
	Tick      time.Duration
}

type Pool struct {
	o Options

	mu      sync.Mutex
	tunnels map[string]*tunnel
	closed  bool
	wg      sync.WaitGroup
	stop    chan struct{}
}

type tunnel struct {
	fp string

	mu       sync.Mutex
	spec     exits.Spec
	run      *run
	started  time.Time
	link     *link
	ctrl     net.Conn
	linkAt   time.Time
	dns      []netip.Addr
	rxBase   uint64
	txBase   uint64
	latency  time.Duration
	err      string
	setupErr bool
	exited   bool
	downAt   time.Time
	retryAt  time.Time
	failures int
	heard    uint64
	sent     uint64
	asked    time.Time
	greeted  bool
	probing  bool
	silent   bool
}

type run struct {
	dir    string
	ln     *net.UnixListener
	cancel context.CancelFunc
	pid    int
}

func New(o Options) *Pool {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Binary == "" {
		o.Binary = findBinary()
	}
	if o.Dir == "" {
		o.Dir = os.TempDir()
	}
	if o.Self == "" {
		o.Self, _ = os.Executable()
	}
	if o.DownAfter <= 0 {
		o.DownAfter = DownAfter
	}
	if o.Tick <= 0 {
		o.Tick = defaultTick
	}
	p := &Pool{o: o, tunnels: map[string]*tunnel{}, stop: make(chan struct{})}
	p.wg.Go(p.loop)
	return p
}

func findBinary() string {
	if p, err := exec.LookPath("openvpn"); err == nil {
		return p
	}
	for _, b := range binaries {
		if st, err := os.Stat(b); err == nil && st.Mode().IsRegular() {
			return b
		}
	}
	return ""
}

func (p *Pool) loop() {
	t := time.NewTicker(p.o.Tick)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.tick()
		}
	}
}

func (p *Pool) Validate(specs []exits.Spec) error {
	if err := exits.Check(specs); err != nil {
		return err
	}
	for _, s := range specs {
		if !validSpec(s) {
			return exits.ErrSpec
		}
	}
	return nil
}

func (p *Pool) Apply(_ context.Context, specs []exits.Spec) error {
	if err := p.Validate(specs); err != nil {
		return err
	}
	var stale []func()
	defer func() { closeAll(stale) }()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return exits.ErrClosed
	}
	want := map[string]bool{}
	for _, s := range specs {
		want[s.ID] = true
		fp := fingerprint(s)
		if t, ok := p.tunnels[s.ID]; ok && t.fp == fp {
			t.mu.Lock()
			t.spec = s
			t.mu.Unlock()
			continue
		} else if ok {
			stale = append(stale, t.detach())
		}
		t := &tunnel{fp: fp, spec: s}
		p.tunnels[s.ID] = t
		p.start(t)
	}
	for id, t := range p.tunnels {
		if !want[id] {
			stale = append(stale, t.detach())
			delete(p.tunnels, id)
		}
	}
	return nil
}

func closeAll(fs []func()) {
	for _, f := range fs {
		f()
	}
}

func (p *Pool) setup(t *tunnel) string {
	s := t.spec
	switch {
	case p.o.Binary == "":
		return "openvpn-missing"
	case p.o.Self == "" || !safeDir(p.o.Dir):
		return "setup"
	case s.OpenVPN.AuthUserPass && !validLogin(s.Login):
		return "login"
	}
	return ""
}

func (p *Pool) start(t *tunnel) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.started = p.o.Now()
	t.downAt, t.retryAt = time.Time{}, time.Time{}
	t.err, t.setupErr, t.exited, t.silent = "", false, false, false
	t.latency = 0
	if code := p.setup(t); code != "" {
		t.err, t.setupErr = code, true
		return
	}
	r, cmd, out, err := p.launch(t.spec)
	if err != nil {
		t.err, t.exited = "start", true
		return
	}
	t.run = r
	p.wg.Go(func() { p.accept(t, r) })
	p.wg.Go(func() { p.watch(t, r, cmd, out) })
}

func (p *Pool) launch(s exits.Spec) (*run, *exec.Cmd, *os.File, error) {
	dir, err := os.MkdirTemp(p.o.Dir, "popcan-ovpn-")
	if err != nil {
		return nil, nil, nil, err
	}
	fail := func(err error) (*run, *exec.Cmd, *os.File, error) {
		_ = os.RemoveAll(dir)
		return nil, nil, nil, err
	}
	if !safeDir(dir) {
		return fail(errors.New("openvpn: unsafe runtime directory"))
	}
	if err := os.Symlink(p.o.Self, filepath.Join(dir, ChildName)); err != nil {
		return fail(err)
	}
	login := s.OpenVPN.AuthUserPass
	if err := os.WriteFile(filepath.Join(dir, configName), []byte(render(s.OpenVPN, dir, login)), 0o600); err != nil {
		return fail(err)
	}
	if login {
		if err := os.WriteFile(filepath.Join(dir, authName), []byte(s.Login.Username+"\n"+s.Login.Password+"\n"), 0o600); err != nil {
			return fail(err)
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, sockName), Net: "unix"})
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, p.o.Binary, "--config", filepath.Join(dir, configName)) //nolint:gosec // the binary is the configured OpenVPN, the arguments are fixed
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
	pr, pw, err := os.Pipe()
	if err != nil {
		cancel()
		_ = ln.Close()
		return fail(err)
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		cancel()
		_ = pr.Close()
		_ = ln.Close()
		return fail(err)
	}
	return &run{dir: dir, ln: ln, cancel: cancel, pid: cmd.Process.Pid}, cmd, pr, nil
}

func (p *Pool) watch(t *tunnel, r *run, cmd *exec.Cmd, out io.ReadCloser) {
	codes := make(chan string, 1)
	go func() { codes <- scan(out) }()
	_ = cmd.Wait()
	var code string
	select {
	case code = <-codes:
	case <-time.After(time.Second):
		_ = out.Close()
		code = <-codes
	}
	_ = out.Close()
	r.cancel()
	_ = r.ln.Close()
	_ = os.RemoveAll(r.dir)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.run != r {
		return
	}
	t.dropLinkLocked()
	t.run = nil
	t.exited = true
	if code == "" {
		code = "exited"
	}
	t.err = code
	p.o.Log.Info("openvpn exit stopped", "exit", t.spec.ID, "code", code)
}

func scan(out io.Reader) string {
	code := ""
	br := bufio.NewReaderSize(out, maxLine)
	for {
		line, err := br.ReadSlice('\n')
		switch {
		case bytes.Contains(line, []byte("AUTH_FAILED")):
			code = "auth"
		case bytes.Contains(line, []byte("Options error")) && code == "":
			code = "options"
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return code
		}
	}
}

func (p *Pool) accept(t *tunnel, r *run) {
	for {
		c, err := r.ln.AcceptUnix()
		if err != nil {
			return
		}
		conn, cfg, err := readHello(c)
		if err != nil {
			_ = c.Close()
			continue
		}
		l, err := newLink(conn, cfg)
		if err != nil {
			_ = conn.Close()
			_ = c.Close()
			continue
		}
		if !t.attach(r, l, c, p.o.Now()) {
			l.close()
			_ = c.Close()
			continue
		}
		p.wg.Go(func() {
			_, _ = io.Copy(io.Discard, c)
			l.close()
			t.mu.Lock()
			if t.link == l {
				t.dropLinkLocked()
			}
			t.mu.Unlock()
		})
	}
}

func (t *tunnel) attach(r *run, l *link, ctrl net.Conn, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.run != r {
		return false
	}
	t.dropLinkLocked()
	t.link, t.ctrl, t.linkAt, t.dns = l, ctrl, now, l.cfg.dns
	t.err, t.failures = "", 0
	t.latency, t.heard, t.sent, t.asked = 0, 0, 0, time.Time{}
	t.greeted, t.probing, t.silent = false, false, false
	return true
}

func (t *tunnel) dropLinkLocked() {
	if t.link != nil {
		t.rxBase += t.link.rx.Load()
		t.txBase += t.link.tx.Load()
		t.link.close()
		_ = t.ctrl.Close()
	}
	t.link, t.ctrl = nil, nil
}

func (t *tunnel) detach() func() {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.run
	t.run = nil
	t.dropLinkLocked()
	return func() {
		if r != nil {
			r.cancel()
			_ = r.ln.Close()
		}
	}
}

func validLogin(l exits.Login) bool {
	ok := func(s string) bool { return s != "" && len(s) <= 256 && !strings.ContainsAny(s, "\x00\r\n") }
	return ok(l.Username) && ok(l.Password)
}

func (p *Pool) healthLocked(id string, t *tunnel, now time.Time) exits.Health {
	h := exits.Health{ID: id, RX: t.rxBase, TX: t.txBase, Latency: t.latency, Error: t.err}
	if t.link != nil {
		h.RX += t.link.rx.Load()
		h.TX += t.link.tx.Load()
	}
	switch {
	case t.setupErr:
		h.State = exits.Off
	case t.link != nil && !t.link.closed() && !t.silent:
		h.State, h.LastHandshake = exits.Up, t.linkAt
		if h.Error != "probe" {
			h.Error = ""
		}
	case !t.exited && !t.silent && t.err == "" && now.Sub(t.started) < p.o.DownAfter:
		h.State = exits.Connecting
	default:
		h.State = exits.Down
		if h.Error == "" {
			h.Error = "connect"
		}
	}
	return h
}

func (p *Pool) snapshot() ([]string, []*tunnel) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := make([]string, 0, len(p.tunnels))
	for id := range p.tunnels {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ts := make([]*tunnel, len(ids))
	for i, id := range ids {
		ts[i] = p.tunnels[id]
	}
	return ids, ts
}

func (p *Pool) Health() []exits.Health {
	ids, ts := p.snapshot()
	now := p.o.Now()
	out := make([]exits.Health, 0, len(ids))
	for i, t := range ts {
		t.mu.Lock()
		out = append(out, p.healthLocked(ids[i], t, now))
		t.mu.Unlock()
	}
	return out
}

// listen probes an exit whose apps get no answer, and says it is silent when a target that answered before does not either.
// OpenVPN itself needs a minute or what the server says, and its protocol answers no packet by itself.
func (p *Pool) listen(t *tunnel, now time.Time) {
	l := t.link
	if l == nil || l.closed() {
		return
	}
	rx, tx := l.rx.Load(), l.tx.Load()
	switch {
	case rx != t.heard:
		t.heard, t.sent, t.asked, t.silent = rx, tx, time.Time{}, false
	case t.asked.IsZero() && tx != t.sent:
		t.asked = now
	}
	waits := !t.asked.IsZero() && now.Sub(t.asked) >= silentAfter && t.latency > 0
	target, ok := probeTarget(l, t.dns, t.spec.OpenVPN.DNS)
	if !ok || t.probing || t.greeted && !waits && !t.silent {
		return
	}
	t.greeted, t.probing = true, true
	p.wg.Go(func() {
		d, err := probe(context.Background(), l, target)
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.link != l {
			return
		}
		t.probing = false
		if err == nil {
			t.latency, t.silent = d, false
		} else if waits && l.rx.Load() == rx {
			t.silent = true
		}
	})
}

func (p *Pool) tick() {
	var stale []func()
	defer func() { closeAll(stale) }()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	now := p.o.Now()
	for id, t := range p.tunnels {
		t.mu.Lock()
		p.listen(t, now)
		h := p.healthLocked(id, t, now)
		restart := false
		switch {
		case h.State != exits.Down:
			t.downAt = time.Time{}
		case t.downAt.IsZero():
			t.downAt = now
		default:
			restart = t.spec.Reconnect > 0 && now.Sub(t.downAt) >= t.spec.Reconnect
		}
		if !restart && !t.setupErr && t.exited {
			if t.retryAt.IsZero() {
				t.retryAt = now.Add(min(p.o.Tick<<min(t.failures, 16), retryMax))
			} else if !now.Before(t.retryAt) {
				restart = true
				t.failures++
			}
		}
		t.mu.Unlock()
		if restart {
			p.o.Log.Info("exit reconnecting", "exit", id)
			stale = append(stale, t.detach())
			p.start(t)
		}
	}
}

func (p *Pool) lookup(exit string) (*tunnel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, exits.ErrClosed
	}
	t, ok := p.tunnels[exit]
	if !ok {
		return nil, exits.ErrUnknown
	}
	return t, nil
}

func (p *Pool) ready(exit string) (*tunnel, *link, error) {
	t, err := p.lookup(exit)
	if err != nil {
		return nil, nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if p.healthLocked(exit, t, p.o.Now()).State != exits.Up {
		return nil, nil, exits.ErrDown
	}
	return t, t.link, nil
}

func (p *Pool) Dial(ctx context.Context, exit, network, addr string) (net.Conn, error) {
	_, l, err := p.ready(exit)
	if err != nil {
		return nil, err
	}
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" || (network != "tcp" && network != "tcp4" && network != "tcp6") {
		return nil, ErrNetwork
	}
	ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	if !usable(ap.Addr()) || !l.has(ap.Addr()) {
		return nil, ErrNoRoute
	}
	c, err := l.dial(ctx, ap)
	if err != nil {
		return nil, errors.New("openvpn: dial failed")
	}
	return c, nil
}

func (p *Pool) Probe(ctx context.Context, exit string) (time.Duration, error) {
	t, l, err := p.ready(exit)
	if err != nil {
		return 0, err
	}
	t.mu.Lock()
	target, ok := probeTarget(l, t.dns, t.spec.OpenVPN.DNS)
	t.mu.Unlock()
	if !ok {
		return 0, ErrNoProbe
	}
	d, err := probe(ctx, l, target)
	if err != nil {
		t.mu.Lock()
		t.err = "probe"
		t.mu.Unlock()
		return 0, exits.ErrDown
	}
	t.mu.Lock()
	t.latency = d
	if t.err == "probe" {
		t.err = ""
	}
	t.mu.Unlock()
	return d, nil
}

func probe(ctx context.Context, l *link, target netip.AddrPort) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	go func() {
		select {
		case <-l.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	begin := time.Now()
	c, err := l.dial(ctx, target)
	if err == nil {
		_ = c.Close()
	} else if !strings.Contains(err.Error(), "refused") {
		return 0, err
	}
	return max(time.Since(begin), time.Microsecond), nil
}

func probeTarget(l *link, pushed []netip.Addr, profile []string) (netip.AddrPort, bool) {
	cands := slices.Clone(pushed)
	for _, d := range profile {
		if a, err := netip.ParseAddr(d); err == nil {
			cands = append(cands, a)
		}
	}
	for _, a := range cands {
		if usable(a) && l.has(a) {
			return netip.AddrPortFrom(a, 53), true
		}
	}
	return netip.AddrPort{}, false
}

func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	close(p.stop)
	var stale []func()
	for id, t := range p.tunnels {
		stale = append(stale, t.detach())
		delete(p.tunnels, id)
	}
	p.mu.Unlock()
	closeAll(stale)
	p.wg.Wait()
	return nil
}

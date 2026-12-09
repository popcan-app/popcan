package iroh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/link"
)

const (
	startLimit    = 10 * time.Second
	stopLimit     = 8 * time.Second
	steady        = time.Minute
	reselectAfter = 2 * time.Minute
	refetchAfter  = time.Hour
	maxProbes     = 16
	maxSocketPath = 100
	maxLogLines   = 64
	maxLogLine    = 200
)

type process struct {
	cancel  context.CancelFunc
	done    chan struct{}
	relay   string
	started time.Time
	lost    time.Time
}

type supervisor struct {
	proc *process

	fails     int
	nextStart time.Time

	ticket      relay.TicketResponse
	loaded      bool
	forgotten   bool
	fetched     time.Time
	ticketFails int
	nextTicket  time.Time

	note string
}

func backoff(fails int, first, most time.Duration) time.Duration {
	d := first
	for range min(max(fails-1, 0), 20) {
		if d *= 2; d >= most {
			return most
		}
	}
	return d
}

func (l *Link) Run(ctx context.Context) {
	defer l.stop()
	l.removeKeys()
	for {
		l.step(ctx)
		var exited <-chan struct{}
		if l.sup.proc != nil {
			exited = l.sup.proc.done
		}
		t := time.NewTimer(l.opt.Poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-exited:
			t.Stop()
			l.exited()
		case <-t.C:
		}
	}
}

func (l *Link) say(note string) {
	if l.sup.note != note {
		l.sup.note = note
		l.opt.Log.Info("relay link", "state", note)
	}
}

func (l *Link) swapKey() {
	k := l.takeKey()
	if k == nil {
		return
	}
	l.stop()
	l.sup.forgotten = false
	l.forgetTicket()
	l.sup.fails, l.sup.nextStart, l.sup.ticketFails, l.sup.nextTicket = 0, time.Time{}, 0, time.Time{}
	l.mu.Lock()
	l.opt.Key, l.id, l.found = k, relay.EndpointID(k.Public().(ed25519.PublicKey)), map[relay.EndpointID]string{}
	l.mu.Unlock()
	l.say("new key")
}

func (l *Link) step(ctx context.Context) {
	l.swapKey()
	if !l.opt.Portal.RelayOn(ctx) {
		l.stop()
		l.forgetTicket()
		l.say("off")
		return
	}
	relays := l.opt.Portal.Relays(ctx)
	if len(relays) == 0 {
		l.stop()
		l.say("no relays")
		return
	}
	if !l.ensureTicket(ctx) {
		l.stop()
		l.say("no ticket")
		return
	}
	if p := l.sup.proc; p != nil {
		l.watch(ctx, p, relays)
	}
	if l.sup.proc != nil || l.opt.Now().Before(l.sup.nextStart) {
		return
	}
	url := l.pick(ctx, relays)
	if url == "" {
		l.say("no healthy relay")
		l.failed()
		return
	}
	if err := l.start(ctx, url); err != nil {
		if ctx.Err() == nil {
			l.say("popcan-link failed to start")
			l.failed()
		}
		return
	}
	l.say("started")
}

func (l *Link) watch(ctx context.Context, p *process, relays []string) {
	if !slices.Contains(relays, p.relay) {
		l.stop()
		return
	}
	line, err := l.control(ctx, "STATUS")
	var st Status
	if err == nil {
		st, err = parseStatus(line, l.ID())
	}
	if err != nil {
		if ctx.Err() == nil {
			l.say("popcan-link does not answer")
			l.stop()
			l.failed()
		}
		return
	}
	l.setUp(st)
	now := l.opt.Now()
	if now.Sub(p.started) >= steady {
		l.sup.fails = 0
	}
	if st.Relay != "" {
		p.lost = time.Time{}
		l.say("connected")
		return
	}
	if p.lost.IsZero() {
		p.lost = now
	}
	if now.Sub(p.lost) < reselectAfter {
		return
	}
	l.say("relay lost")
	p.lost = now
	switch url := l.pick(ctx, relays); url {
	case "":
	case p.relay:
		if now.Sub(l.sup.fetched) >= refetchAfter {
			l.sup.ticket.RenewAt = now
		}
	default:
		l.stop()
	}
}

func (l *Link) failed() {
	l.sup.fails++
	l.sup.nextStart = l.opt.Now().Add(backoff(l.sup.fails, time.Second, 5*time.Minute))
}

func (l *Link) exited() {
	l.setDown()
	if l.sup.proc != nil {
		l.sup.proc.cancel()
		l.sup.proc = nil
		l.say("popcan-link exited")
		l.failed()
	}
}

func (l *Link) stop() {
	l.setDown()
	p := l.sup.proc
	if p == nil {
		return
	}
	l.sup.proc = nil
	p.cancel()
	<-p.done
}

func (l *Link) pick(ctx context.Context, relays []string) string {
	for _, u := range relays[:min(len(relays), maxProbes)] {
		if !l.opt.Portal.RelayOn(ctx) {
			return ""
		}
		if relayText(u) && l.opt.Probe(ctx, u) {
			return u
		}
	}
	return ""
}

func (l *Link) ticketPath() string { return filepath.Join(l.opt.Dir, "ticket") }

func (l *Link) removeKeys() {
	stale, _ := filepath.Glob(filepath.Join(l.opt.Dir, ".key-*"))
	for _, f := range append(stale, filepath.Join(l.opt.Dir, "key")) {
		_ = os.Remove(f)
	}
}

func (l *Link) forgetTicket() {
	s := &l.sup
	if s.forgotten {
		return
	}
	stale, _ := filepath.Glob(filepath.Join(l.opt.Dir, ".ticket-*"))
	for _, f := range append(stale, l.ticketPath()) {
		_ = os.Remove(f)
	}
	s.ticket, s.loaded, s.forgotten, s.fetched = relay.TicketResponse{}, true, true, time.Time{}
	if s.ticketFails == 0 {
		s.nextTicket = time.Time{}
	}
}

func (l *Link) ensureTicket(ctx context.Context) bool {
	s, now := &l.sup, l.opt.Now()
	if !s.loaded {
		s.loaded = true
		s.ticket = l.storedTicket()
	}
	valid := now.Before(s.ticket.ExpiresAt)
	if valid && now.Before(s.ticket.RenewAt) || now.Before(s.nextTicket) {
		return valid
	}
	res, err := l.opt.Portal.RelayTicket(ctx, l.opt.Key)
	if err == nil {
		err = l.storeTicket(res)
	}
	if err != nil {
		s.ticketFails++
		wait := backoff(s.ticketFails, time.Minute, time.Hour)
		if busy, ok := errors.AsType[*link.Busy](err); ok {
			wait = max(wait, busy.After)
		}
		s.nextTicket = now.Add(wait)
		l.opt.Log.Info("relay ticket not renewed", "valid", valid)
		return valid
	}
	s.ticket, s.fetched, s.ticketFails, s.nextTicket, s.forgotten = res, now, 0, now.Add(time.Minute), false
	return now.Before(res.ExpiresAt)
}

func (l *Link) storedTicket() relay.TicketResponse {
	f, err := os.Open(l.ticketPath())
	if err != nil {
		return relay.TicketResponse{}
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, relay.MaxText+2))
	text, ok := strings.CutSuffix(string(raw), "\n")
	if err != nil || !ok {
		return relay.TicketResponse{}
	}
	res, err := relay.NewTicketResponse(text)
	if err != nil {
		return relay.TicketResponse{}
	}
	body, err := relay.EncodeTicketResponse(res)
	if err != nil {
		return relay.TicketResponse{}
	}
	if res, err = relay.DecodeTicketResponse(body, l.ID()); err != nil {
		return relay.TicketResponse{}
	}
	return res
}

func (l *Link) storeTicket(res relay.TicketResponse) error {
	return writeFile(l.opt.Dir, "ticket", res.Ticket+"\n")
}

func writeFile(dir, name, content string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func (l *Link) start(ctx context.Context, url string) error {
	if len(l.socket) > maxSocketPath {
		return ErrInput
	}
	if err := writeFile(l.opt.Dir, "key", hex.EncodeToString(l.opt.Key[:ed25519.SeedSize])+"\n"); err != nil {
		return err
	}
	key := filepath.Join(l.opt.Dir, "key")
	defer func() { _ = os.Remove(key) }()
	pctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(pctx, l.opt.Binary, "--key", key, "--socket", l.socket, "--bind", l.opt.Bind, "--relay", url, "--relay-token", l.ticketPath())
	cmd.Env = []string{}
	cmd.Dir = l.opt.Dir
	cmd.Stderr = &logWriter{log: l.opt.Log}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopLimit
	cmd.SysProcAttr = sysProcAttr()
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	p := &process{cancel: cancel, done: make(chan struct{}), relay: url, started: l.opt.Now()}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	l.sup.proc = p
	st, err := l.awaitHelper(ctx, p)
	if err == nil {
		l.setUp(st)
		err = l.syncAllowed(ctx)
	}
	if err != nil {
		l.stop()
	}
	return err
}

func (l *Link) awaitHelper(ctx context.Context, p *process) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	for {
		line, err := l.control(ctx, "STATUS")
		if err == nil {
			return parseStatus(line, l.ID())
		}
		select {
		case <-p.done:
			return Status{}, ErrDown
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return Status{}, ErrDown
		}
	}
}

type logWriter struct {
	log   *slog.Logger
	buf   []byte
	lines int
}

func (w *logWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 && w.lines < maxLogLines {
		i := bytes.IndexByte(p, '\n')
		part := p
		if i >= 0 {
			part = p[:i]
		}
		w.buf = append(w.buf, part[:min(len(part), maxLogLine-len(w.buf))]...)
		if i < 0 {
			break
		}
		w.log.Info("popcan-link", "line", strings.ToValidUTF8(string(w.buf), "?"))
		w.buf, w.lines, p = w.buf[:0], w.lines+1, p[i+1:]
	}
	return n, nil
}

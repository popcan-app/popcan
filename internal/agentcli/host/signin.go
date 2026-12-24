package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	signInTimeout = 10 * time.Minute
	pageTimeout   = 45 * time.Second
	codeTimeout   = time.Minute

	maxPage       = 4096
	maxUserCode   = 32
	MaxSignInCode = 4096
)

// SignInPage is the vendor's page the owner signs in on. With a Code the owner types it there and the sign-in ends by
// itself; without one the page shows a one-time code for FinishSignIn.
type SignInPage struct {
	URL     string
	Code    string
	Expires time.Time
}

// signIn is one running sign-in command of a CLI. Its output is searched for the page and kept nowhere.
type signIn struct {
	cancel context.CancelFunc
	code   *io.PipeWriter
	page   chan SignInPage
	done   chan struct{}
	ok     bool
	sent   bool
	ended  atomic.Bool
}

// end stops a sign-in and waits until its container is gone.
func (s *signIn) end() {
	if s != nil {
		s.ended.Store(true)
		s.cancel()
		<-s.done
	}
}

// errNoPage is a sign-in command that ended before it printed its page.
var errNoPage = fmt.Errorf("%w before it had a page to sign in on", ErrFailed)

// StartSignIn runs the CLI's own sign-in command and returns the page it prints. An earlier one ends. A command that ends
// without its page has most often not reached the vendor, so it runs once more.
func (h *Host) StartSignIn(ctx context.Context, id string) (SignInPage, error) {
	g, err := h.find(id)
	if err != nil {
		return SignInPage{}, err
	}
	g.signing.Lock()
	defer g.signing.Unlock()
	page, err := h.startSignIn(ctx, g)
	if errors.Is(err, errNoPage) {
		page, err = h.startSignIn(ctx, g)
	}
	return page, err
}

func (h *Host) startSignIn(ctx context.Context, g *agent) (SignInPage, error) {
	h.mu.Lock()
	old := g.signIn
	h.mu.Unlock()
	old.end()

	h.mu.Lock()
	if !g.on || g.state != StateSignIn || h.o.Runtime == nil {
		h.mu.Unlock()
		return SignInPage{}, ErrNoSignIn
	}
	run, cancel := context.WithTimeout(h.base, signInTimeout)
	in, code := io.Pipe()
	s := &signIn{cancel: cancel, code: code, page: make(chan SignInPage, 1), done: make(chan struct{})}
	g.signIn, g.refused = s, false
	h.wg.Go(func() { h.runSignIn(run, g, s, in) })
	h.mu.Unlock()

	page, err := s.first(ctx)
	if err != nil {
		return SignInPage{}, err
	}
	page.Expires = h.o.Now().Add(signInTimeout)
	return page, nil
}

// first waits for the page. A command that ended right after it printed one still has one.
func (s *signIn) first(ctx context.Context) (SignInPage, error) {
	wait := time.NewTimer(pageTimeout)
	defer wait.Stop()
	select {
	case page := <-s.page:
		return page, nil
	case <-s.done:
		select {
		case page := <-s.page:
			return page, nil
		default:
		}
		if s.ended.Load() {
			return SignInPage{}, ErrFailed
		}
		return SignInPage{}, errNoPage
	case <-wait.C:
		s.end()
		return SignInPage{}, ErrFailed
	case <-ctx.Done():
		s.end()
		return SignInPage{}, ctx.Err()
	}
}

func (h *Host) runSignIn(ctx context.Context, g *agent, s *signIn, in *io.PipeReader) {
	defer close(s.done)
	defer s.cancel()
	defer in.Close()
	c := h.container(g, agentcli.RoleSignIn)
	c.Name += "-sign-in"
	c.Input = in
	c.Cmd = append([]string{"sh", "-c", `exec "$@" 2>&1`, "sh"}, g.a.SignIn().Command...)
	find := finder{hosts: g.a.SignIn().Hosts, code: g.a.SignIn().Code}
	out := &lines{max: 64 << 10, total: 1 << 20, each: func(b []byte) {
		if find.line(string(b)) {
			s.page <- find.page
		}
	}}
	exit, err := h.o.Runtime.Run(ctx, c, out)
	ok := err == nil && exit == 0 && h.probe(ctx, g)
	if !ok && !s.ended.Load() {
		h.o.Log.Debug("external agent: a sign-in ended", "agent", g.a.Info().ID, "exit", exit, "page", find.done, "err", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s.ok = ok
	if g.signIn == s {
		g.signIn = nil
	}
	if !ok && !s.ended.Load() && g.a.SignIn().Code != nil {
		g.refused = true
	}
	if ok && g.on && g.state == StateSignIn {
		g.ready()
		g.probed = h.o.Now()
	}
}

// FinishSignIn passes the code from the vendor's page to the CLI that waits for it. The code goes nowhere else.
func (h *Host) FinishSignIn(ctx context.Context, id, code string) error {
	g, err := h.find(id)
	if err != nil {
		return err
	}
	if code = strings.TrimSpace(code); !validCode(code) {
		return ErrCode
	}
	h.mu.Lock()
	s := g.signIn
	if s == nil || s.sent || g.a.SignIn().Code != nil {
		h.mu.Unlock()
		return ErrNoSignIn
	}
	s.sent = true
	h.mu.Unlock()
	stuck := time.AfterFunc(codeTimeout, s.cancel)
	defer stuck.Stop()
	if _, err := io.WriteString(s.code, code+"\n"); err != nil {
		return ErrNoSignIn
	}
	select {
	case <-s.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !s.ok {
		return ErrCode
	}
	return nil
}

// CancelSignIn ends a sign-in the owner gave up on.
func (h *Host) CancelSignIn(id string) error {
	g, err := h.find(id)
	if err != nil {
		return err
	}
	h.mu.Lock()
	s := g.signIn
	h.mu.Unlock()
	s.end()
	return nil
}

func validCode(code string) bool {
	return code != "" && len(code) <= MaxSignInCode && !strings.ContainsFunc(code, func(r rune) bool { return r <= ' ' || r > '~' })
}

var colours = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// finder reads a sign-in's untrusted output until it has the page, and the code when the CLI prints one.
type finder struct {
	hosts []string
	code  *regexp.Regexp
	page  SignInPage
	done  bool
}

// line says once that everything is there.
func (f *finder) line(text string) bool {
	if f.done {
		return false
	}
	if f.code != nil {
		text = colours.ReplaceAllString(text, "")
	}
	if f.page.URL == "" {
		f.page.URL = pageIn(text, f.hosts)
	}
	if f.page.URL == "" {
		return false
	}
	if f.code != nil {
		code := f.code.FindString(strings.ReplaceAll(text, f.page.URL, " "))
		if !validCode(code) || len(code) > maxUserCode {
			return false
		}
		f.page.Code = code
	}
	f.done = true
	return true
}

// pageIn finds the address of a sign-in page in a line of untrusted output.
func pageIn(line string, hosts []string) string {
	for f := range strings.FieldsFuncSeq(line, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune("\"'<>`\\", r) }) {
		if len(f) > maxPage || !strings.HasPrefix(f, "https://") {
			continue
		}
		if u, err := url.Parse(f); err == nil && u.User == nil && slices.Contains(hosts, u.Host) {
			return u.String()
		}
	}
	return ""
}

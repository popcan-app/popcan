package host

import (
	"context"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
)

const (
	signInTimeout = 10 * time.Minute
	pageTimeout   = 45 * time.Second
	codeTimeout   = time.Minute

	maxPage       = 4096
	MaxSignInCode = 4096
)

// SignInPage is the vendor's page the owner signs in on. It shows a one-time code for FinishSignIn.
type SignInPage struct {
	URL     string
	Expires time.Time
}

// signIn is one running sign-in command of a CLI. Its output is searched for the page and kept nowhere.
type signIn struct {
	cancel context.CancelFunc
	code   *io.PipeWriter
	page   chan string
	done   chan struct{}
	ok     bool
	sent   bool
}

// end stops a sign-in and waits until its container is gone.
func (s *signIn) end() {
	if s != nil {
		s.cancel()
		<-s.done
	}
}

// StartSignIn runs the CLI's own sign-in command and returns the page it prints. An earlier one ends.
func (h *Host) StartSignIn(ctx context.Context, id string) (SignInPage, error) {
	g, err := h.find(id)
	if err != nil {
		return SignInPage{}, err
	}
	g.signing.Lock()
	defer g.signing.Unlock()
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
	s := &signIn{cancel: cancel, code: code, page: make(chan string, 1), done: make(chan struct{})}
	g.signIn = s
	h.wg.Go(func() { h.runSignIn(run, g, s, in) })
	h.mu.Unlock()

	wait := time.NewTimer(pageTimeout)
	defer wait.Stop()
	select {
	case page := <-s.page:
		return SignInPage{URL: page, Expires: h.o.Now().Add(signInTimeout)}, nil
	case <-s.done:
		return SignInPage{}, ErrFailed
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
	hosts := g.a.SignIn().Hosts
	found := false
	out := &lines{max: 64 << 10, total: 1 << 20, each: func(b []byte) {
		if page := pageIn(string(b), hosts); page != "" && !found {
			found = true
			s.page <- page
		}
	}}
	exit, err := h.o.Runtime.Run(ctx, c, out)
	ok := err == nil && exit == 0 && h.probe(ctx, g)
	h.mu.Lock()
	defer h.mu.Unlock()
	s.ok = ok
	if g.signIn == s {
		g.signIn = nil
	}
	if ok && g.on && g.state == StateSignIn {
		g.state, g.probed = StateReady, h.o.Now()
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
	if s == nil || s.sent {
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

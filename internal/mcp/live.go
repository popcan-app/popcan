package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const (
	defaultPoll     = 5 * time.Second
	aliveEvery      = 25 * time.Second
	maxStreams      = 32
	maxTokenStreams = 4
	listenMethod    = "subscriptions/listen"
	toolsChanged    = `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`
)

var errStreams = errors.New("too many open streams for this token")

// streams caps the connections that stay open to hear about changed tools.
type streams struct {
	mu      sync.Mutex
	all     int
	byToken map[string]int
}

func (s *streams) enter(token string) (leave func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all >= maxStreams || s.byToken[token] >= maxTokenStreams {
		return nil, errStreams
	}
	s.all++
	s.byToken[token]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.all--
		if s.byToken[token]--; s.byToken[token] == 0 {
			delete(s.byToken, token)
		}
	}, nil
}

func toolsOf(ctx context.Context, cfg Config, c toolbox.Caller) ([]toolbox.Tool, error) {
	fns, more, err := cfg.Box.Functions(ctx, c)
	if err != nil {
		return cfg.Box.List(c, toolbox.GroupSkill, toolbox.GroupCard), err
	}
	groups := []string{toolbox.GroupSkill, toolbox.GroupCard}
	if more {
		groups = append(groups, toolbox.GroupMore)
	}
	return append(cfg.Box.List(c, groups...), fns...), nil
}

func printOf(t toolbox.Tool) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q %t", t.Description, t.Schema, t.Mutates))
	return hex.EncodeToString(sum[:8])
}

// listed is what one server has told its client, by tool name and a print of the tool.
type listed struct {
	cfg   Config
	s     *sdk.Server
	tools map[string]string
	cards map[string]bool
}

func (l *listed) sync(c toolbox.Caller, tools []toolbox.Tool) {
	now := map[string]bool{}
	for _, t := range tools {
		now[t.Name] = true
		if p := printOf(t); l.tools[t.Name] != p {
			l.tools[t.Name] = p
			l.add(c, t)
		}
	}
	var gone []string
	for name := range l.tools {
		if !now[name] {
			gone = append(gone, name)
			delete(l.tools, name)
		}
	}
	if len(gone) > 0 {
		l.s.RemoveTools(gone...)
	}
}

// still is the caller behind a token as it is now; false ends its stream.
func still(ctx context.Context, cfg Config, token string) (toolbox.Caller, bool) {
	if cfg.Enabled != nil && !cfg.Enabled(ctx) {
		return toolbox.Caller{}, false
	}
	p, err := cfg.Auth.Authenticate(ctx, token)
	if err != nil || !p.Can(Scope) {
		return toolbox.Caller{}, false
	}
	return CallerFor(p), true
}

// watch keeps the tools current while a client listens for changes; the SDK then tells it.
func (l *listed) watch(token string, open *streams) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method != listenMethod {
				return next(ctx, method, req)
			}
			leave, err := open.enter(token)
			if err != nil {
				return nil, err
			}
			defer leave()
			ctx, stop := l.cfg.streaming(ctx)
			var wg sync.WaitGroup
			defer wg.Wait()
			defer stop()
			wg.Go(func() {
				tick := time.NewTicker(l.cfg.Poll)
				defer tick.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
					}
					c, ok := still(ctx, l.cfg, token)
					if !ok {
						stop()
						return
					}
					if tools, err := toolsOf(ctx, l.cfg, c); err == nil {
						l.sync(c, tools)
					}
				}
			})
			return next(ctx, method, req)
		}
	}
}

func (cfg Config) streaming(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	forget := context.AfterFunc(cfg.Stop, cancel)
	return ctx, func() { forget(); cancel() }
}

func printAll(tools []toolbox.Tool) string {
	prints := make([]string, len(tools))
	for i, t := range tools {
		prints[i] = t.Name + printOf(t)
	}
	slices.Sort(prints)
	return fmt.Sprint(prints)
}

// announce is the stream clients of the protocols before 2026-07-28 open with GET. This endpoint keeps no sessions,
// so all it carries is that the tools changed.
func announce(w http.ResponseWriter, r *http.Request, cfg Config, p auth.Principal, token string, open *streams) {
	out := http.NewResponseController(w)
	leave, err := open.enter(token)
	if err != nil {
		http.Error(w, errtext.Of(err), http.StatusTooManyRequests)
		return
	}
	defer leave()
	ctx, stop := cfg.streaming(r.Context())
	defer stop()
	tools, err := toolsOf(ctx, cfg, CallerFor(p))
	was := printAll(tools)
	known := err == nil
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if out.Flush() != nil {
		return
	}
	poll, alive := time.NewTicker(cfg.Poll), time.NewTicker(aliveEvery)
	defer poll.Stop()
	defer alive.Stop()
	for {
		text := ": alive\n\n"
		select {
		case <-ctx.Done():
			return
		case <-alive.C:
		case <-poll.C:
			c, ok := still(ctx, cfg, token)
			if !ok {
				return
			}
			tools, err := toolsOf(ctx, cfg, c)
			if err != nil {
				continue
			}
			now := printAll(tools)
			if known && now == was {
				continue
			}
			tell := known
			was, known = now, true
			if !tell {
				continue
			}
			text = "event: message\ndata: " + toolsChanged + "\n\n"
		}
		if _, err := fmt.Fprint(w, text); err != nil || out.Flush() != nil {
			return
		}
	}
}

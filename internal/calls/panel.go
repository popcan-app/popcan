package calls

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	MaxPanelMessage = 64 << 10
	panelQueue      = 32
)

type Panel struct {
	out    chan []byte
	closed chan struct{}
	host   string
	checks atomic.Bool
}

type PanelIn struct {
	Type  string `json:"type"`
	Call  string `json:"call,omitempty"`
	Line  string `json:"line,omitempty"`
	To    string `json:"to,omitempty"`
	SDP   string `json:"sdp,omitempty"`
	Held  bool   `json:"held,omitempty"`
	Digit string `json:"digit,omitempty"`
	Text  string `json:"text,omitempty"`
}

type PanelOut struct {
	Type  string     `json:"type"`
	Calls []LiveCall `json:"calls,omitempty"`
	Call  string     `json:"call,omitempty"`
	SDP   string     `json:"sdp,omitempty"`
	Code  string     `json:"code,omitempty"`
	Text  string     `json:"text,omitempty"`
}

func (s *Service) Attach() (*Panel, error) {
	p := &Panel{out: make(chan []byte, panelQueue), closed: make(chan struct{})}
	s.mu.Lock()
	if len(s.panels) >= maxPanels {
		s.mu.Unlock()
		return nil, ErrFull
	}
	s.panels[p] = struct{}{}
	s.mu.Unlock()
	p.send(PanelOut{Type: "state", Calls: s.Live(p)})
	return p, nil
}

func (s *Service) Detach(p *Panel) {
	s.mu.Lock()
	delete(s.panels, p)
	var mine []*liveCall
	var joining []voice.PanelLeg
	for _, c := range s.live {
		switch {
		case c.panel != p:
		case c.joining != nil:
			joining = append(joining, c.joining)
		default:
			mine = append(mine, c)
		}
	}
	s.mu.Unlock()
	for _, l := range joining {
		_ = l.Hangup(context.Background())
	}
	for _, c := range mine {
		c.end()
	}
	close(p.closed)
}

func (p *Panel) Out() <-chan []byte { return p.out }

func (p *Panel) send(m PanelOut) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	select {
	case p.out <- b:
	default:
	}
}

func (p *Panel) sendAnswer(call, sdp string) {
	p.send(PanelOut{Type: "answer", Call: call, SDP: sdp})
}

func (s *Service) broadcast() {
	s.mu.Lock()
	ps := make([]*Panel, 0, len(s.panels))
	for p := range s.panels {
		ps = append(ps, p)
	}
	for _, k := range s.devices {
		k.changed()
	}
	s.mu.Unlock()
	for _, p := range ps {
		p.send(PanelOut{Type: "state", Calls: s.Live(p)})
	}
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, ErrInvalid):
		return "invalid"
	case errors.Is(err, ErrNotFound):
		return "gone"
	case errors.Is(err, ErrNoVoice):
		return "novoice"
	case errors.Is(err, ErrPaused):
		return "paused"
	case errors.Is(err, ErrBusy):
		return "taken"
	}
	return "failed"
}

func (s *Service) Handle(ctx context.Context, p *Panel, raw []byte) {
	if len(raw) > MaxPanelMessage || !utf8.Valid(raw) {
		p.send(PanelOut{Type: "error", Code: "invalid"})
		return
	}
	var m PanelIn
	if err := json.Unmarshal(raw, &m); err != nil {
		p.send(PanelOut{Type: "error", Code: "invalid"})
		return
	}
	if len(m.Call) > 64 || len(m.Line) > 64 || len(m.To) > 64 || len(m.Digit) > 1 {
		p.send(PanelOut{Type: "error", Call: m.Call, Code: "invalid"})
		return
	}
	var err error
	switch m.Type {
	case "dial":
		if m.SDP == "" {
			err = ErrInvalid
			break
		}
		if m.Call, err = s.Dial(ctx, p, m.Line, m.To, m.SDP); err == nil {
			return
		}
	case "answer":
		if m.SDP == "" {
			err = ErrInvalid
			break
		}
		err = s.Claim(ctx, p, m.Call, m.SDP)
	case "decline", "hangup":
		err = s.Hangup(p, m.Call)
	case "hold":
		err = s.Hold(p, m.Call, m.Held)
	case "dtmf":
		r, _ := utf8.DecodeRuneInString(m.Digit)
		err = s.Digit(p, m.Call, r)
	case "say":
		go func() {
			if err := s.Say(ctx, m.Call, m.Text); err != nil {
				p.send(PanelOut{Type: "error", Call: m.Call, Code: sayCode(err)})
			}
		}()
	case "check":
		if m.SDP == "" {
			err = ErrInvalid
			break
		}
		err = s.check(ctx, p, m.SDP)
	default:
		err = ErrInvalid
	}
	if err != nil {
		p.send(PanelOut{Type: "error", Call: m.Call, Code: errorCode(err)})
	}
}

const checkID = "check"

// check sets up a panel's sound without a call and says whether it worked.
func (s *Service) check(ctx context.Context, p *Panel, sdp string) error {
	if !p.checks.CompareAndSwap(false, true) {
		return ErrBusy
	}
	ans, leg, err := s.soft.Accept(ctx, sdp, voice.PCMU, s.reach(ctx, p))
	if err != nil {
		p.checks.Store(false)
		p.send(PanelOut{Type: "checked", Code: "failed"})
	} else {
		p.sendAnswer(checkID, ans)
		go s.checked(ctx, p, leg)
	}
	return nil
}

func (s *Service) checked(ctx context.Context, p *Panel, leg voice.PanelLeg) {
	code := "media"
	select {
	case <-leg.Ready():
		code = "ok"
	case <-leg.Done():
	case <-ctx.Done():
	}
	_ = leg.Hangup(context.WithoutCancel(ctx))
	p.checks.Store(false)
	p.send(PanelOut{Type: "checked", Code: code})
}

func sortLive(cs []LiveCall) {
	slices.SortFunc(cs, func(a, b LiveCall) int {
		if a.Started != b.Started {
			return int(a.Started - b.Started)
		}
		return strings.Compare(a.ID, b.ID)
	})
}

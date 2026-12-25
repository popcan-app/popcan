package calls

import (
	"context"
	"slices"
	"strings"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	minCode   = 3
	maxCode   = 12
	maxHeard  = 20
	waitedDay = 24 * time.Hour
)

// WaitInput is what the owner, or a task inside a sign-in the owner answered, waits for.
type WaitInput struct {
	Line string `json:"line" maxLength:"64"`
	Mode string `json:"mode" enum:"number,voice,unknown" doc:"Where the code is: in the caller's number, said by a voice, or not known"`
	From string `json:"from,omitempty" maxLength:"64" doc:"The number that will call, when it is known"`
}

// ForTask names the task a wait belongs to, and the app or site the code is for.
type ForTask struct{ Work, App, Site string }

// WaitCall is a call that came to a wait. Its number may be the code, so only the owner's session sees it.
type WaitCall struct {
	Call     string `json:"call"`
	At       int64  `json:"at"`
	Number   string `json:"number,omitempty" doc:"Missing when the caller hides it"`
	Answered bool   `json:"answered"`
}

type CallWait struct {
	ID    string     `json:"id"`
	Line  string     `json:"line"`
	Mode  string     `json:"mode" enum:"number,voice,unknown"`
	From  string     `json:"from,omitempty"`
	For   string     `json:"for" enum:"owner,agent"`
	Site  string     `json:"site,omitempty"`
	Until int64      `json:"until" doc:"Milliseconds since 1970"`
	Calls []WaitCall `json:"calls"`
	task  string
}

type CallWaitList struct {
	Items []CallWait `json:"items"`
}

// WaitCode is a code for the task that waits: the digits of the number that called, or what the owner heard.
type WaitCode struct {
	Work, App, Line, Ref, Code string
}

type openWait struct {
	wire.Wait
	app   string
	calls []WaitCall
}

func (w *openWait) view() CallWait {
	return CallWait{
		ID: w.ID, Line: w.Line, Mode: string(w.Mode), From: w.From, For: string(w.For), Site: w.Site, Until: w.Until, Calls: slices.Clone(w.calls), task: w.Task,
	}
}

// OpenWait opens a wait for the owner, or for a task when who names one. The same wait again is the open one.
func (s *Service) OpenWait(ctx context.Context, in WaitInput, who ForTask) (CallWait, error) {
	line, _, err := s.lineTrunk(ctx, in.Line)
	if err != nil {
		return CallWait{}, err
	}
	w := &openWait{
		ID: ids.New("cw_"), Line: line.ID, Mode: wire.WaitMode(in.Mode), For: wire.WaitOfOwner,
		Task: who.Work, Site: textcap.Line(who.Site, 200), Until: s.now().Add(wire.MaxWait).UnixMilli(), app: who.App, calls: []WaitCall{},
	}
	if who.Work != "" {
		w.For = wire.WaitOfAgent
	}
	if strings.TrimSpace(in.From) != "" {
		if w.From = checkNumber(in.From, line.Number).to; w.From == "" {
			return CallWait{}, ErrInvalid
		}
		if r, ok := strings.CutPrefix(w.From, "00"); ok && len(r) > 6 {
			w.From = "+" + r
		}
	}
	if w.Validate() != nil {
		return CallWait{}, ErrInvalid
	}
	s.mu.Lock()
	s.pruneWaits()
	for _, o := range s.waits {
		if o.Line == w.Line && o.Mode == w.Mode && o.From == w.From && o.Task == w.Task {
			defer s.mu.Unlock()
			return o.view(), nil
		}
	}
	if len(s.waits) >= wire.MaxWaits {
		s.mu.Unlock()
		return CallWait{}, ErrFull
	}
	s.waits = append(s.waits, w)
	out := w.view()
	s.mu.Unlock()
	time.AfterFunc(wire.MaxWait, func() { _ = s.CloseWait(w.ID) })
	s.log.Info("wait for a call opened", "wait", w.ID, "line", w.Line, "mode", in.Mode)
	s.broadcast()
	return out, nil
}

// WaitForTask opens a wait for a task on the line it names, or on the only one with voice, and answers the line's number.
// An extension has none that anybody outside its server could call, so there the number is empty.
func (s *Service) WaitForTask(ctx context.Context, in WaitInput, who ForTask) (w CallWait, number string, err error) {
	if who.Work == "" {
		return CallWait{}, "", ErrInvalid
	}
	if in.Line == "" {
		trunks, err := s.st.Q.CallTrunkList(ctx)
		if err != nil {
			return CallWait{}, "", err
		}
		if len(trunks) != 1 {
			return CallWait{}, "", ErrInvalid
		}
		in.Line = trunks[0].LineID.String
	}
	if w, err = s.OpenWait(ctx, in, who); err != nil {
		return CallWait{}, "", err
	}
	line, err := s.st.Q.TelLineGet(ctx, w.Line)
	if err != nil || extension(line.Number) {
		return w, "", err
	}
	return w, line.Number, nil
}

func (s *Service) CloseWait(id string) error {
	s.mu.Lock()
	n := len(s.waits)
	s.waits = slices.DeleteFunc(s.waits, func(w *openWait) bool { return w.ID == id })
	closed := len(s.waits) < n
	s.mu.Unlock()
	if !closed {
		return ErrNotFound
	}
	s.broadcast()
	return nil
}

// EndTaskWaits ends the waits of tasks that are over.
func (s *Service) EndTaskWaits(live func(work string) bool) {
	var over []string
	for _, w := range s.Waits().Items {
		if w.task != "" && !live(w.task) {
			over = append(over, w.ID)
		}
	}
	for _, id := range over {
		_ = s.CloseWait(id)
	}
}

func (s *Service) Waits() CallWaitList {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneWaits()
	out := CallWaitList{Items: make([]CallWait, 0, len(s.waits))}
	for _, w := range s.waits {
		out.Items = append(out.Items, w.view())
	}
	return out
}

// pruneWaits drops the waits whose time is up. The caller holds Service.mu.
func (s *Service) pruneWaits() {
	now := s.now().UnixMilli()
	s.waits = slices.DeleteFunc(s.waits, func(w *openWait) bool { return w.Until <= now })
}

// GiveCode hands the code the owner heard to the task that waits.
func (s *Service) GiveCode(ctx context.Context, id, typed string) error {
	code, ok := spokenCode(typed)
	if !ok {
		return ErrInvalid
	}
	s.mu.Lock()
	s.pruneWaits()
	i := slices.IndexFunc(s.waits, func(w *openWait) bool { return w.ID == id && w.Task != "" })
	if i < 0 {
		s.mu.Unlock()
		return ErrNotFound
	}
	w := *s.waits[i]
	s.mu.Unlock()
	s.waitCode(ctx, WaitCode{Work: w.Task, App: w.app, Line: w.Line, Ref: ids.New("heard_"), Code: code})
	return nil
}

func spokenCode(typed string) (string, bool) {
	code := strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, typed)
	if len(code) < minCode || len(code) > maxCode {
		return "", false
	}
	for _, r := range code {
		if (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return "", false
		}
	}
	return code, true
}

// waitOf is the open wait a call belongs to. A saved contact belongs to one only when it names the number, and a call
// that fits two waits belongs to none.
func (s *Service) waitOf(line, peer string, contact bool) (wire.Wait, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneWaits()
	var found []wire.Wait
	for _, w := range s.waits {
		if w.Line == line && (w.From == "" && !contact || w.From != "" && samePeer(w.From, peer)) {
			found = append(found, w.Wait)
		}
	}
	if len(found) != 1 {
		return wire.Wait{}, false
	}
	return found[0], true
}

// came notes a call at its wait, and gives the digits of its number to the task when the code may be in them.
func (s *Service) came(ctx context.Context, w wire.Wait, c *liveCall, digits bool) {
	app := ""
	s.mu.Lock()
	if i := slices.IndexFunc(s.waits, func(o *openWait) bool { return o.ID == w.ID }); i >= 0 {
		o := s.waits[i]
		app = o.app
		if !slices.ContainsFunc(o.calls, func(x WaitCall) bool { return x.Call == c.id }) && len(o.calls) < maxHeard {
			o.calls = append(o.calls, WaitCall{Call: c.id, At: s.now().UnixMilli(), Number: c.peer})
		}
	}
	s.mu.Unlock()
	if code := strings.TrimPrefix(c.peer, "+"); digits && isDigits(code) && w.Task != "" {
		s.waitCode(ctx, WaitCode{Work: w.Task, App: app, Line: w.Line, Ref: c.id, Code: code})
	}
	s.broadcast()
}

func isDigits(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

// answerWaited answers a call for its wait. Nobody speaks; devices may listen and take it.
func (s *Service) answerWaited(ctx context.Context, c *liveCall, o voice.Offer) {
	far, err := o.Answer(ctx)
	if err != nil {
		s.finish(ctx, c, "missed", wire.EndMissed)
		return
	}
	defer func() { _ = far.Hangup(context.WithoutCancel(ctx)) }()
	s.mu.Lock()
	for _, w := range s.waits {
		for i := range w.calls {
			if w.calls[i].Call == c.id {
				w.calls[i].Answered = true
			}
		}
	}
	s.mu.Unlock()
	s.update(c, func() { c.status, c.answered, c.holder = "active", s.now(), holder{kind: wire.ByWait} })
	s.bridge(ctx, c, far, nil)
}

// mayAnswerWaited counts one more call answered for a wait on this line, unless the day's are used up.
func (s *Service) mayAnswerWaited(ctx context.Context, c *liveCall) bool {
	n, err := s.st.Q.CallWaitAnswer(ctx, db.CallWaitAnswerParams{ID: c.id, Since: s.now().Add(-waitedDay).Unix(), Most: wire.WaitCallsPerDay})
	return err == nil && n > 0
}

func (s *Service) heldByWait(c *liveCall) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return c.holder.kind == wire.ByWait
}

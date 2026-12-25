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
	minCode  = 3
	maxCode  = 12
	maxHeard = 20
	// ranOutKeep is how long a wait whose time is up is still listed.
	ranOutKeep = time.Hour
	waitedDay  = 24 * time.Hour
)

// WaitInput is what the owner, or a task inside a sign-in the owner answered, waits for.
type WaitInput struct {
	Line  string `json:"line,omitempty" maxLength:"64" doc:"Needed unless again is set"`
	Mode  string `json:"mode,omitempty" enum:"number,voice,unknown" doc:"Where the code is: in the caller's number, said by a voice, or not known; needed unless again is set"`
	From  string `json:"from,omitempty" maxLength:"64" doc:"The number that will call, when it is known"`
	Again string `json:"again,omitempty" maxLength:"64" doc:"The id of a wait that ran out: the same one opens again, for its task too, and takes its place"`
}

// ForTask names the task a wait belongs to with its chat and title, and the app or site the code is for.
type ForTask struct{ Work, App, Site, Chat, Title string }

type CallTask struct {
	Chat  string `json:"chat,omitempty" doc:"The id of its chat"`
	Title string `json:"title"`
}

// WaitCall is a call that came to a wait. Its number may be the code, so only the owner's session sees it.
type WaitCall struct {
	Call     string `json:"call"`
	At       int64  `json:"at"`
	Number   string `json:"number,omitempty" doc:"Missing when the caller hides it"`
	Answered bool   `json:"answered"`

	State     string `json:"state" enum:"ringing,active,ended"`
	AnswersAt int64  `json:"answersAt,omitempty" doc:"Milliseconds since 1970: when Popcan answers it while it rings"`
	Seconds   int    `json:"seconds" doc:"How long an ended call lasted"`
	Recorded  bool   `json:"recorded" doc:"Its sound can be played by the id of the call"`
	Given     bool   `json:"given" doc:"The task got a code from this call"`

	// brought means that the code came with this call, also when no task got it.
	brought bool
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

	State  string    `json:"state" enum:"open,over" doc:"over: the time ran out; it is listed for an hour more"`
	Opened int64     `json:"opened" doc:"Milliseconds since 1970"`
	Task   *CallTask `json:"task,omitempty"`
	Given  int64     `json:"given,omitempty" doc:"Milliseconds since 1970: when the task last got a code"`

	task string
}

type CallWaitList struct {
	Items []CallWait `json:"items"`
}

// WaitCode is a code for the task that waits: the digits of the number that called, or what the owner heard.
type WaitCode struct {
	Work, App, Line, Ref, Code string
}

// WaitStop says that the owner stopped the last wait of a task, or with Open that the task has a wait again.
type WaitStop struct {
	Work string
	Open bool
	// Settled means that the task got a code from it before, or that its time was up.
	Settled bool
}

type openWait struct {
	wire.Wait
	who    ForTask
	calls  []WaitCall
	opened int64
	given  int64
	// arrived means that the code came; from then on only whoever brought it belongs to the wait.
	arrived bool
	over    bool
	// done means that the task of a wait that ran out is over.
	done bool
}

func (w *openWait) view() CallWait {
	out := CallWait{
		State: "open", Opened: w.opened, Given: w.given, ID: w.ID, Line: w.Line, Mode: string(w.Mode), From: w.From, For: string(w.For), Site: w.Site, Until: w.Until, Calls: slices.Clone(w.calls), task: w.Task,
	}
	if w.over {
		out.State = "over"
	}
	if w.Task != "" && w.who.Title != "" {
		out.Task = &CallTask{Chat: w.who.Chat, Title: w.who.Title}
	}
	return out
}

// OpenWait opens a wait for the owner, or for a task when who names one. The same wait again is the open one.
func (s *Service) OpenWait(ctx context.Context, in WaitInput, who ForTask) (CallWait, error) {
	line, _, err := s.lineTrunk(ctx, in.Line)
	if err != nil {
		return CallWait{}, err
	}
	w := &openWait{
		ID: ids.New("cw_"), Line: line.ID, Mode: wire.WaitMode(in.Mode), For: wire.WaitOfOwner,
		Task: who.Work, Site: textcap.Line(who.Site, 200), Until: s.now().Add(wire.MaxWait).UnixMilli(), who: who, opened: s.now().UnixMilli(), calls: []WaitCall{},
	}
	w.who.Title = textcap.Line(who.Title, 200)
	if who.Work != "" {
		w.For = wire.WaitOfAgent
	}
	if strings.TrimSpace(in.From) != "" {
		if w.From = waitedNumber(in.From, line.Number); w.From == "" {
			return CallWait{}, ErrFrom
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
	if w.Task != "" {
		s.tellTask(w.Task, true, false)
	}
	time.AfterFunc(wire.MaxWait, func() { s.runOut(w.ID) })
	s.log.Info("wait for a call opened", "wait", w.ID, "line", w.Line, "mode", in.Mode)
	s.broadcast()
	return out, nil
}

// WaitAgain opens a wait that ran out once more, for the task it was for.
func (s *Service) WaitAgain(ctx context.Context, id string) (CallWait, error) {
	s.mu.Lock()
	s.pruneWaits()
	i := slices.IndexFunc(s.ranOut, func(w *openWait) bool { return w.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return CallWait{}, ErrNotFound
	}
	w := *s.ranOut[i]
	busy := false
	for _, c := range s.live {
		busy = busy || c.wait == id && !c.isOver()
	}
	s.mu.Unlock()
	if w.done {
		return CallWait{}, ErrTaskOver
	}
	if busy {
		return CallWait{}, ErrBusy
	}
	out, err := s.OpenWait(ctx, WaitInput{Line: w.Line, Mode: string(w.Mode), From: w.From}, w.who)
	if err != nil {
		return CallWait{}, err
	}
	_ = s.CloseWait(id)
	return out, nil
}

// runOut ends a wait whose time is up and keeps it listed.
func (s *Service) runOut(id string) {
	s.mu.Lock()
	s.moveOver(func(w *openWait) bool { return w.ID == id })
	s.mu.Unlock()
	s.broadcast()
}

// moveOver takes waits off the open ones. The caller holds Service.mu.
func (s *Service) moveOver(gone func(*openWait) bool) {
	s.waits = slices.DeleteFunc(s.waits, func(w *openWait) bool {
		if !gone(w) {
			return false
		}
		w.over = true
		s.ranOut = append(s.ranOut, w)
		return true
	})
	if n := len(s.ranOut) - wire.MaxWaits; n > 0 {
		s.ranOut = slices.Delete(s.ranOut, 0, n)
	}
}

// StopWait ends a wait, tells its task and hangs up what it holds: a call that still rings for it or that nobody took from
// it.
func (s *Service) StopWait(id string) error {
	w, err := s.closeWait(id)
	if err != nil {
		return err
	}
	if w.Task != "" {
		s.tellTask(w.Task, false, w.over || w.given != 0)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.live {
		if c.wait == id && !c.isOver() && (c.status == string(wire.Ringing) || c.holder.kind == wire.ByWait) {
			c.end()
		}
	}
	return nil
}

// tellTask passes on that a task has a wait or none, unless that changed meanwhile: whoever changed it tells it then.
func (s *Service) tellTask(work string, open, settled bool) {
	s.telling.Lock()
	defer s.telling.Unlock()
	s.mu.Lock()
	now := slices.ContainsFunc(s.waits, func(o *openWait) bool { return o.Task == work })
	s.mu.Unlock()
	if now == open {
		s.waitStopped(WaitStop{Work: work, Open: open, Settled: settled})
	}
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

// CloseWait ends a wait, or takes one that ran out off the list.
func (s *Service) CloseWait(id string) error {
	_, err := s.closeWait(id)
	return err
}

func (s *Service) closeWait(id string) (openWait, error) {
	is := func(w *openWait) bool { return w.ID == id }
	s.mu.Lock()
	all := slices.Concat(s.waits, s.ranOut)
	i := slices.IndexFunc(all, is)
	if i < 0 {
		s.mu.Unlock()
		return openWait{}, ErrNotFound
	}
	w := *all[i]
	s.waits, s.ranOut = slices.DeleteFunc(s.waits, is), slices.DeleteFunc(s.ranOut, is)
	s.mu.Unlock()
	s.broadcast()
	return w, nil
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
	s.mu.Lock()
	kept := slices.Clone(s.ranOut)
	s.mu.Unlock()
	for _, w := range kept {
		if w.Task != "" && !live(w.Task) {
			s.mu.Lock()
			w.done = true
			s.mu.Unlock()
		}
	}
}

// WaitList is every open wait and the ones that ran out within the last hour, with what became of their calls.
func (s *Service) WaitList(ctx context.Context) (CallWaitList, error) {
	out := CallWaitList{Items: []CallWait{}}
	var ended []string
	s.mu.Lock()
	s.pruneWaits()
	for _, w := range slices.Concat(s.waits, s.ranOut) {
		v := w.view()
		for i := range v.Calls {
			c := &v.Calls[i]
			c.State = "ended"
			if l := s.live[c.Call]; l != nil && !l.isOver() {
				c.State = "active"
				if l.status == string(wire.Ringing) {
					c.State, c.AnswersAt = "ringing", millis(l.answers)
				}
				continue
			}
			ended = append(ended, c.Call)
		}
		out.Items = append(out.Items, v)
	}
	s.mu.Unlock()
	if len(ended) == 0 {
		return out, nil
	}
	rows, err := s.st.Q.ConversationCalls(ctx, ended)
	if err != nil {
		return CallWaitList{}, err
	}
	logged := map[string]db.TelCall{}
	for _, r := range rows {
		logged[r.ID] = r
	}
	for _, w := range out.Items {
		for i, c := range w.Calls {
			r, ok := logged[c.Call]
			if ok && c.State == "ended" {
				w.Calls[i].Seconds, w.Calls[i].Recorded = int(r.Duration), r.Media != ""
			}
		}
	}
	return out, nil
}

// Waits are the open waits.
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

// pruneWaits ends the waits whose time is up and forgets the ones that ran out long ago. The caller holds Service.mu.
func (s *Service) pruneWaits() {
	now := s.now()
	s.moveOver(func(w *openWait) bool { return w.Until <= now.UnixMilli() })
	s.ranOut = slices.DeleteFunc(s.ranOut, func(w *openWait) bool { return w.Until <= now.Add(-ranOutKeep).UnixMilli() })
}

// GiveCode hands the code the owner heard to the task that waits, also from a call that went on after the wait ran out.
// The code is from call, or from the last call that came.
func (s *Service) GiveCode(ctx context.Context, id, call, typed string) error {
	code, ok := spokenCode(typed)
	if !ok {
		return ErrInvalid
	}
	s.mu.Lock()
	s.pruneWaits()
	all := slices.Concat(s.waits, s.ranOut)
	i := slices.IndexFunc(all, func(w *openWait) bool { return w.ID == id && w.Task != "" })
	if i < 0 {
		s.mu.Unlock()
		return ErrNotFound
	}
	w := all[i]
	if w.done {
		s.mu.Unlock()
		return ErrTaskOver
	}
	if call == "" && len(w.calls) > 0 {
		call = w.calls[len(w.calls)-1].Call
	}
	if call != "" && !w.gave(call, s.now()) {
		s.mu.Unlock()
		return ErrNotFound
	}
	w.given, w.arrived = s.now().UnixMilli(), true
	task, line, who := w.Task, w.Line, w.who
	s.mu.Unlock()
	s.waitCode(ctx, WaitCode{Work: task, App: who.App, Line: line, Ref: heardRef(call), Code: code})
	s.keepTask(ctx, id, call, who)
	s.broadcast()
	return nil
}

// heardRef names a code the owner typed by the call it was heard in, so that it goes with the call.
func heardRef(call string) string { return strings.TrimPrefix(call+":"+ids.New("heard_"), ":") }

// gave notes that the task got a code from a call of its wait. The caller holds Service.mu.
func (w *openWait) gave(call string, at time.Time) bool {
	for i := range w.calls {
		if w.calls[i].Call == call {
			w.calls[i].Given, w.given = true, at.UnixMilli()
			w.calls[i].brought, w.arrived = true, true
			return true
		}
	}
	return false
}

// brought notes that the code came with a call. The caller holds Service.mu.
func (w *openWait) brought(call string) {
	for i := range w.calls {
		if w.calls[i].Call == call {
			w.calls[i].brought, w.arrived = true, true
		}
	}
}

// keepTask notes in the call history which task got a code from a call.
func (s *Service) keepTask(ctx context.Context, wait, call string, who ForTask) {
	if call == "" || who.Title == "" {
		return
	}
	if _, err := s.st.Q.CallLogSetTask(ctx, db.CallLogSetTaskParams{Task: textcap.Line(who.Chat, 64), TaskTitle: who.Title, ID: call, Wait: wait}); err != nil {
		s.log.Warn("call log failed", "call", call)
	}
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

// takes says whether a call from this number is for the wait.
func (w *openWait) takes(peer string, contact bool) bool {
	if w.From != "" {
		return samePeer(w.From, peer)
	}
	return !contact && (!w.arrived || slices.ContainsFunc(w.calls, func(c WaitCall) bool { return c.brought && samePeer(c.Number, peer) }))
}

// waitOf is the open wait a call belongs to. A saved contact belongs to one only when it names the number, and a call
// that fits two waits belongs to none.
func (s *Service) waitOf(line, peer string, contact bool) (wire.Wait, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneWaits()
	var found []wire.Wait
	for _, w := range s.waits {
		if w.Line == line && w.takes(peer, contact) {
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
	code := strings.TrimPrefix(c.peer, "+")
	brings := digits && isDigits(code)
	gives := brings && w.Task != ""
	var who ForTask
	s.mu.Lock()
	all := slices.Concat(s.waits, s.ranOut)
	if i := slices.IndexFunc(all, func(o *openWait) bool { return o.ID == w.ID }); i >= 0 {
		o := all[i]
		who = o.who
		if !slices.ContainsFunc(o.calls, func(x WaitCall) bool { return x.Call == c.id }) && len(o.calls) < maxHeard {
			o.calls = append(o.calls, WaitCall{Call: c.id, At: s.now().UnixMilli(), Number: c.peer})
		}
		if gives {
			o.gave(c.id, s.now())
		} else if brings {
			o.brought(c.id)
		}
	}
	s.mu.Unlock()
	if gives {
		s.waitCode(ctx, WaitCode{Work: w.Task, App: who.App, Line: w.Line, Ref: c.id, Code: code})
		s.keepTask(ctx, w.ID, c.id, who)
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
	for _, w := range slices.Concat(s.waits, s.ranOut) {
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

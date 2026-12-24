package widgets

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

var (
	ErrKeyUsed = errors.New("widgets: this key belongs to another tap")

	// What a Runner answers when it cannot run a function.
	ErrNoFunction  = errors.New("widgets: no such function")
	ErrNotApproved = errors.New("widgets: the function is not approved")
	ErrDenied      = errors.New("widgets: a rule of the owner refuses it")
	ErrPaused      = errors.New("widgets: the skill is paused")
	ErrBusy        = errors.New("widgets: too much is running")
)

const (
	OutcomeDone     = "done"
	OutcomeStarted  = "started"
	OutcomeConfirm  = "confirm"
	OutcomeAnswered = "answered"
	OutcomeOpen     = "open"
	OutcomeStale    = "stale"
	OutcomeRefused  = "refused"

	ReasonChanged     = "changed"
	ReasonInput       = "input"
	ReasonNothing     = "nothing_to_undo"
	ReasonLimit       = "limit"
	ReasonNotApproved = "not_approved"
	ReasonPaused      = "paused"
	ReasonBusy        = "busy"
	ReasonGone        = "gone"
	ReasonFailed      = "failed"
	ReasonLost        = "lost"
	ReasonDenied      = "denied"

	tapDone     = "done"
	tapAnswered = "answered"
	tapStarted  = "started"
	tapWaiting  = "waiting"
	tapDenied   = "denied"
	tapFailed   = "failed"
	tapLost     = "lost"

	// PaymentTTL is how long the owner has to confirm a payment.
	PaymentTTL = 10 * time.Minute

	tapsFor  = 7 * 24 * time.Hour
	tapsKept = 5000
	maxInput = 16 << 10
)

// Function is what a tap has to know about a skill function before it runs it.
type Function struct {
	Why  string
	Tree string
	Pays bool
	// Apps are the apps it works in, its own first, for the owner's rules about them.
	Apps []string
}

// Runner runs the skill functions behind a widget's buttons, with the rights of a widget and never of the owner.
type Runner interface {
	Function(ctx context.Context, ref string) (Function, error)
	// Start runs a function; confirmed is the version of the skill whose payment the owner allowed, empty without one.
	Start(ctx context.Context, ref string, params json.RawMessage, confirmed string) (run string, err error)
	// Outcome tells whether a run is over and whether it did its work.
	Outcome(ctx context.Context, run string) (over, ok bool)
}

// PaymentRequest is what the owner has to see before a button of a widget may pay. Everything the maker of the widget
// wrote is a quote.
type PaymentRequest struct {
	ID string
	// Widget is the title of the widget, or of the page the button is on.
	Widget string
	Label  string
	Ref    string
	Why    string
	Params json.RawMessage
	Apps   []string
}

// Payments is the one seam between widgets and paying: a tap on a function that pays never runs it, it asks here. The
// answer comes back through PaymentAnswered. ErrInvalid says that the owner could not be
// shown all of it, ErrDenied that a rule of the owner refuses it.
type Payments interface {
	Confirm(ctx context.Context, r PaymentRequest) (item string, err error)
}

func (s *Service) SetRunner(r Runner)     { s.runner = r }
func (s *Service) SetPayments(p Payments) { s.pay = p }

// TapRequest is one press: what, as the viewer saw it, and a key of its own, so that the same press sent twice acts once.
type TapRequest struct {
	Action  string                     `json:"action" minLength:"16" maxLength:"16" pattern:"^[a-z2-7]+$" doc:"The id from the widget's taps"`
	Version int64                      `json:"version" doc:"updatedAt of the widget the owner looked at"`
	Key     string                     `json:"key" minLength:"16" maxLength:"64" pattern:"^[A-Za-z0-9_-]+$" doc:"Made anew for every press and sent again with a retry"`
	Size    string                     `json:"size,omitempty" enum:"s,m,l,w" doc:"The size the widget was shown in"`
	Done    *bool                      `json:"done,omitempty" doc:"For a check: ticked or not"`
	Undo    bool                       `json:"undo,omitempty" doc:"For a check or a counter: take the last tap back"`
	Text    string                     `json:"text,omitempty" maxLength:"2000" doc:"For a prompt"`
	Fields  map[string]json.RawMessage `json:"fields,omitempty" doc:"For a button with fields: their values by name"`
}

// TapAnswer is the widget after the tap, and what the tap did.
type TapAnswer struct {
	Outcome  string           `json:"outcome" enum:"done,started,confirm,answered,open,stale,refused"`
	Reason   string           `json:"reason,omitempty" enum:"changed,input,nothing_to_undo,limit,not_approved,paused,busy,gone,failed,lost,denied" doc:"Why nothing was done"`
	Repeated bool             `json:"repeated,omitempty" doc:"This tap had already come; it was not done again"`
	Run      string           `json:"run,omitempty" doc:"The run the tap started, or the run to open"`
	Inbox    string           `json:"inbox,omitempty" doc:"The Inbox item where the owner confirms the payment"`
	Open     string           `json:"open,omitempty" doc:"The page of the panel to open"`
	Widget   *home.HomeWidget `json:"widget,omitempty" doc:"The widget as it is now; absent when it is not shown"`
}

func validKey(k string) bool {
	return len(k) >= 16 && len(k) <= 64 && strings.Trim(k, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == ""
}

func (r TapRequest) sum() string {
	raw, _ := json.Marshal(struct {
		Action string
		Done   *bool
		Undo   bool
		Text   string
		Fields map[string]json.RawMessage
	}{r.Action, r.Done, r.Undo, r.Text, r.Fields})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// plan is what a tap will do once it is allowed to.
type plan struct {
	change *change
	base   string
	undo   bool
	answer *WidgetAnswer
	kept   *widgetdef.Kept
	params map[string]any
	// already is a tap for what the widget shows, such as a tick made on another screen a moment before. It still counts
	// as an answer: the maker may have chosen that option beforehand.
	already bool
}

// Tap does what the owner pressed on a widget, once for a key, and answers with the widget as it is afterwards.
func (s *Service) Tap(ctx context.Context, id string, in TapRequest) (TapAnswer, error) {
	a, err := s.press(ctx, id, in)
	if a.Widget != nil {
		a.Widget.ShowSize(in.Size)
	}
	return a, err
}

func (s *Service) press(ctx context.Context, id string, in TapRequest) (TapAnswer, error) {
	if !ValidID(id) {
		return TapAnswer{}, ErrNotFound
	}
	if !validKey(in.Key) || len(in.Action) != 16 {
		return TapAnswer{}, invalid("key", "invalid")
	}
	ctx = context.WithoutCancel(ctx)
	s.writes.Lock()
	defer s.writes.Unlock()
	sum := in.sum()
	row, err := s.q.GetWidgetTap(ctx, db.GetWidgetTapParams{WidgetID: id, Key: in.Key})
	if err == nil {
		if row.Sum != sum {
			return TapAnswer{}, ErrKeyUsed
		}
		return s.again(ctx, row)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return TapAnswer{}, err
	}
	w, err := s.get(ctx, id)
	if err != nil {
		return TapAnswer{}, err
	}
	if slug, ok := strings.CutPrefix(w.Owner, "skill:"); ok && s.paused != nil && s.paused(ctx, slug) {
		return s.reply(ctx, id, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonPaused})
	}
	w, t, found, err := s.tapped(ctx, w, in.Action)
	if err != nil {
		return TapAnswer{}, err
	}
	if !found {
		if in.Version == w.UpdatedAt {
			return s.reply(ctx, id, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonInput})
		}
		return s.reply(ctx, id, TapAnswer{Outcome: OutcomeStale, Reason: ReasonChanged})
	}
	p, reason := w.plan(t, in, s.now().Unix())
	if reason != "" {
		return s.reply(ctx, id, TapAnswer{Outcome: OutcomeRefused, Reason: reason})
	}
	if widgetdef.IsState(t.Action) {
		return s.change(ctx, w, t, db.WidgetTap{ID: ids.New("tap_"), WidgetID: id, Key: in.Key, Sum: sum, Status: tapDone, At: s.now().Unix()})
	}
	if page, ok := widgetdef.OpenPage(t.Action); ok {
		return s.reply(ctx, id, TapAnswer{Outcome: OutcomeOpen, Open: page})
	}
	if widgetdef.ValidRun(t.Action) {
		return s.reply(ctx, id, TapAnswer{Outcome: OutcomeOpen, Run: t.Action})
	}
	row = db.WidgetTap{ID: ids.New("tap_"), WidgetID: id, Key: in.Key, Sum: sum, Status: tapDone, At: s.now().Unix()}
	if p.already {
		p.change = nil
		if t.Action != widgetdef.ActionAnswer {
			t.Action = ""
		}
	}
	if t.Action == "" || t.Action == widgetdef.ActionAnswer {
		if t.Action != "" {
			row.Status = tapAnswered
		}
		if err := s.record(ctx, w, row, p); err != nil {
			return TapAnswer{}, err
		}
		return s.reply(ctx, id, TapAnswer{Outcome: row.Status})
	}
	return s.runTap(ctx, w, t, row, p)
}

// change does a tap on a value a view keeps: no function runs, only the view is drawn again.
func (s *Service) change(ctx context.Context, w Widget, t widgetdef.Tap, row db.WidgetTap) (TapAnswer, error) {
	st, err := widgetdef.ParseState(t.Action)
	if err != nil {
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonInput})
	}
	slug, bySkill := strings.CutPrefix(w.Owner, "skill:")
	if bySkill && s.drawable != nil {
		if err := s.drawable(ctx, slug, w.ID); err != nil {
			return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonOf(err)})
		}
	}
	kept, changed, err := w.state.Kept.Apply(st)
	switch {
	case errors.Is(err, widgetdef.ErrStateLimit):
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonLimit})
	case err != nil:
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeStale, Reason: ReasonChanged})
	}
	p := plan{}
	if changed {
		p.kept = &kept
	}
	if err := s.record(ctx, w, row, p); err != nil {
		return TapAnswer{}, err
	}
	if bySkill && changed && s.redraw != nil {
		s.redraw(slug)
	}
	return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeDone})
}

// tapped finds what was pressed, and the size of the widget it is on when a view draws each on its own.
func (s *Service) tapped(ctx context.Context, w Widget, action string) (Widget, widgetdef.Tap, bool, error) {
	all, err := s.variants(ctx, w)
	if err != nil {
		return w, widgetdef.Tap{}, false, err
	}
	for _, v := range all {
		view, _ := viewOf(v, s.maker(ctx, v.Owner), nil)
		taps := widgetdef.Taps(view)
		if i := slices.IndexFunc(taps, func(t widgetdef.Tap) bool { return t.ID == action }); i >= 0 {
			return v, taps[i], true, nil
		}
	}
	return w, widgetdef.Tap{}, false, nil
}

func (s *Service) runTap(ctx context.Context, w Widget, t widgetdef.Tap, row db.WidgetTap, p plan) (TapAnswer, error) {
	refuse := func(err error) (TapAnswer, error) {
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonOf(err)})
	}
	if s.runner == nil {
		return refuse(ErrNoFunction)
	}
	fn, err := s.runner.Function(ctx, t.Action)
	if err != nil {
		return refuse(err)
	}
	params, err := json.Marshal(p.params)
	if err != nil || len(params) > maxInput {
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonInput})
	}
	row.Ref, row.Status = t.Action, tapStarted
	if fn.Pays {
		return s.askToPay(ctx, w, t, row, fn, params)
	}
	if err := s.record(ctx, w, row, p); err != nil {
		return TapAnswer{}, err
	}
	run, err := s.runner.Start(ctx, t.Action, params, "")
	if err != nil {
		if err := s.failed(ctx, row, true, p.change); err != nil {
			return TapAnswer{}, err
		}
		return refuse(err)
	}
	if err := s.q.SetWidgetTapRun(ctx, db.SetWidgetTapRunParams{RunID: run, ID: row.ID}); err != nil {
		return TapAnswer{}, err
	}
	return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeStarted, Run: run})
}

// askToPay leaves the widget as it is: nothing on the card may say it was paid before the owner allowed it.
func (s *Service) askToPay(ctx context.Context, w Widget, t widgetdef.Tap, row db.WidgetTap, fn Function, params json.RawMessage) (TapAnswer, error) {
	open, err := s.q.WaitingWidgetTap(ctx, db.WaitingWidgetTapParams{WidgetID: w.ID, Sum: row.Sum})
	if err == nil && row.At-open.At < int64(PaymentTTL/time.Second) {
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeConfirm, Inbox: open.Item, Repeated: true})
	}
	if err == nil {
		_, err = s.q.MoveWidgetTap(ctx, db.MoveWidgetTapParams{Status: tapDenied, ID: open.ID, Was: tapWaiting})
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return TapAnswer{}, err
	}
	if s.pay == nil {
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: ReasonBusy})
	}
	row.Status, row.Params, row.Tree = tapWaiting, string(params), fn.Tree
	if err := s.record(ctx, w, row, plan{}); err != nil {
		return TapAnswer{}, err
	}
	item, err := s.pay.Confirm(ctx, PaymentRequest{ID: row.ID, Widget: w.Title, Label: t.Label, Ref: t.Action, Why: fn.Why, Params: params, Apps: fn.Apps})
	if err != nil {
		if err := s.q.DeleteWidgetTap(ctx, row.ID); err != nil {
			return TapAnswer{}, err
		}
		reason := ReasonBusy
		switch {
		case errors.Is(err, ErrInvalid):
			reason = ReasonInput
		case errors.Is(err, ErrDenied):
			reason = ReasonDenied
		}
		return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeRefused, Reason: reason})
	}
	if err := s.q.SetWidgetTapItem(ctx, db.SetWidgetTapItemParams{Item: item, ID: row.ID}); err != nil {
		return TapAnswer{}, err
	}
	return s.reply(ctx, w.ID, TapAnswer{Outcome: OutcomeConfirm, Inbox: item})
}

// PaymentAnswered is the owner's word on a PaymentRequest. Only the first one counts, and it runs the very version of the
// skill the request was made for.
func (s *Service) PaymentAnswered(ctx context.Context, id string, allowed bool) error {
	ctx = context.WithoutCancel(ctx)
	s.writes.Lock()
	defer s.writes.Unlock()
	row, err := s.q.GetWidgetTapByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	to := tapDenied
	if allowed {
		to = tapStarted
	}
	n, err := s.q.MoveWidgetTap(ctx, db.MoveWidgetTapParams{Status: to, ID: id, Was: tapWaiting})
	if err != nil || n != 1 || !allowed {
		return err
	}
	if s.runner == nil {
		return ErrNoFunction
	}
	run, err := s.runner.Start(ctx, row.Ref, json.RawMessage(row.Params), row.Tree)
	if err != nil {
		_, _ = s.q.MoveWidgetTap(ctx, db.MoveWidgetTapParams{Status: tapFailed, ID: id, Was: tapStarted})
		return err
	}
	// It is paid for by now, so an error would be a lie. A tap without its run is lost after a restart.
	_ = s.q.SetWidgetTapRun(ctx, db.SetWidgetTapRunParams{RunID: run, ID: id})
	return nil
}

// RunEnded settles the tap that started a run: when the function failed, the widget stops showing what the tap changed.
func (s *Service) RunEnded(ctx context.Context, run string, ok bool) {
	s.writes.Lock()
	defer s.writes.Unlock()
	row, err := s.q.GetWidgetTapByRun(ctx, run)
	if err != nil || row.Status != tapStarted {
		return
	}
	s.settle(ctx, row, ok)
	s.forget(row.WidgetID)
}

// RunMoved follows a run that waited for the owner and went on as another one, which may be over already.
func (s *Service) RunMoved(ctx context.Context, run, next string) {
	s.writes.Lock()
	defer s.writes.Unlock()
	row, err := s.q.GetWidgetTapByRun(ctx, run)
	if err != nil || row.Status != tapStarted || s.runner == nil {
		return
	}
	if err := s.q.SetWidgetTapRun(ctx, db.SetWidgetTapRunParams{RunID: next, ID: row.ID}); err != nil {
		return
	}
	if over, ok := s.runner.Outcome(ctx, next); over {
		s.settle(ctx, row, ok)
		s.forget(row.WidgetID)
	}
}

// Recover settles the taps whose functions a restart cut off.
func (s *Service) Recover(ctx context.Context) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	if err := s.q.ForgetUnaskedTaps(ctx); err != nil {
		return err
	}
	rows, err := s.q.StartedWidgetTaps(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.RunID == "" {
			_, _ = s.q.MoveWidgetTap(ctx, db.MoveWidgetTapParams{Status: tapLost, ID: row.ID, Was: tapStarted})
			_ = s.undo(ctx, s.q, row)
			continue
		}
		if s.runner == nil {
			continue
		}
		if over, ok := s.runner.Outcome(ctx, row.RunID); over {
			s.settle(ctx, row, ok)
		}
	}
	return nil
}

func (s *Service) settle(ctx context.Context, row db.WidgetTap, ok bool) {
	if ok {
		_, _ = s.q.MoveWidgetTap(ctx, db.MoveWidgetTapParams{Status: tapDone, ID: row.ID, Was: tapStarted})
		return
	}
	_ = s.failed(ctx, row, false, changeOf(row))
}

// failed takes back what a tap changed. drop forgets the tap too: its function never started, so the same press may try
// again.
func (s *Service) failed(ctx context.Context, row db.WidgetTap, drop bool, ch *change) error {
	return s.tx(ctx, func(q *db.Queries) error {
		if drop {
			if err := q.DeleteWidgetTap(ctx, row.ID); err != nil {
				return err
			}
		} else if _, err := q.MoveWidgetTap(ctx, db.MoveWidgetTapParams{Status: tapFailed, ID: row.ID, Was: tapStarted}); err != nil {
			return err
		}
		if ch == nil {
			return nil
		}
		return takeBack(ctx, q, row, *ch)
	})
}

func (s *Service) undo(ctx context.Context, q *db.Queries, row db.WidgetTap) error {
	ch := changeOf(row)
	if ch == nil {
		return nil
	}
	return takeBack(ctx, q, row, *ch)
}

func changeOf(row db.WidgetTap) *change {
	ch := &change{}
	if json.Unmarshal([]byte(row.Change), ch) != nil {
		return nil
	}
	return ch
}

func takeBack(ctx context.Context, q *db.Queries, row db.WidgetTap, ch change) error {
	w, err := q.GetWidget(ctx, row.WidgetID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	st := readState(w.State)
	if !st.takeBack(ch, row.ID) {
		return nil
	}
	return q.UpdateWidgetState(ctx, db.UpdateWidgetStateParams{State: st.encode(), ID: w.ID})
}

// record writes the tap and what it changes as one, so a restart never leaves one without the other.
func (s *Service) record(ctx context.Context, w Widget, row db.WidgetTap, p plan) error {
	st := w.state
	st.Cells = cloneCells(st.Cells)
	if p.change != nil {
		raw, err := json.Marshal(p.change)
		if err != nil {
			return err
		}
		row.Change = string(raw)
		st.set(*p.change, p.base, p.undo, row.ID, row.At)
	}
	if p.answer != nil {
		st.answer(*p.answer)
	}
	if p.kept != nil {
		st.Kept = *p.kept
	}
	return s.tx(ctx, func(q *db.Queries) error {
		n, err := q.InsertWidgetTap(ctx, db.InsertWidgetTapParams{
			ID: row.ID, WidgetID: row.WidgetID, Key: row.Key, Sum: row.Sum, Status: row.Status, Ref: row.Ref, Params: row.Params, Tree: row.Tree, Change: row.Change, At: row.At,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrKeyUsed
		}
		if err := q.PruneWidgetTaps(ctx, db.PruneWidgetTapsParams{Before: row.At - int64(tapsFor/time.Second), Keep: tapsKept}); err != nil {
			return err
		}
		if p.change == nil && p.answer == nil && p.kept == nil {
			return nil
		}
		return q.UpdateWidgetState(ctx, db.UpdateWidgetStateParams{State: st.encode(), ID: w.ID})
	})
}

func cloneCells(in map[string]cell) map[string]cell {
	out := make(map[string]cell, len(in)+1)
	maps.Copy(out, in)
	return out
}

func (s *Service) again(ctx context.Context, row db.WidgetTap) (TapAnswer, error) {
	a := TapAnswer{Repeated: true, Run: row.RunID, Inbox: row.Item}
	switch row.Status {
	case tapStarted:
		a.Outcome = OutcomeStarted
	case tapWaiting:
		a.Outcome = OutcomeConfirm
	case tapAnswered:
		a.Outcome = OutcomeAnswered
	case tapDenied:
		a.Outcome, a.Reason = OutcomeRefused, ReasonDenied
	case tapFailed:
		a.Outcome, a.Reason = OutcomeRefused, ReasonFailed
	case tapLost:
		a.Outcome, a.Reason = OutcomeRefused, ReasonLost
	default:
		a.Outcome = OutcomeDone
	}
	return s.reply(ctx, row.WidgetID, a)
}

// reply adds the widget as it is now.
func (s *Service) reply(ctx context.Context, id string, a TapAnswer) (TapAnswer, error) {
	if a.Outcome != OutcomeStale && a.Outcome != OutcomeRefused && !a.Repeated {
		s.forget(id)
	}
	w, err := s.Get(ctx, id)
	if errors.Is(err, ErrNotFound) && a.Repeated {
		return a, nil
	}
	if err != nil {
		return TapAnswer{}, err
	}
	if slug, ok := strings.CutPrefix(w.Owner, "skill:"); ok && s.paused != nil && s.paused(ctx, slug) {
		return a, nil
	}
	maker := s.maker(ctx, w.Owner)
	shown, ok := toHome(w, func(w Widget) widgetdef.WidgetDefinition {
		v, _ := viewOf(w, maker, s.look(ctx))
		return v
	}, maker)
	if !ok {
		return a, nil
	}
	all, err := s.variants(ctx, w)
	if err != nil {
		return TapAnswer{}, err
	}
	for _, v := range all[1:] {
		if shown.BySize == nil {
			shown.BySize = map[string]*widgetdef.WidgetDefinition{}
		}
		def, _ := viewOf(v, maker, s.look(ctx))
		shown.BySize[v.Size] = &def
	}
	one := []home.HomeWidget{shown}
	s.markFailing(ctx, one)
	if hw, ok := home.Shown(HomeSource, one[0]); ok {
		a.Widget = &hw
	}
	return a, nil
}

// ReasonOf is the reason for what a Runner answered.
func ReasonOf(err error) string {
	switch {
	case errors.Is(err, ErrNotApproved):
		return ReasonNotApproved
	case errors.Is(err, ErrDenied):
		return ReasonDenied
	case errors.Is(err, ErrPaused):
		return ReasonPaused
	case errors.Is(err, ErrBusy):
		return ReasonBusy
	case errors.Is(err, ErrNoFunction):
		return ReasonGone
	}
	return ReasonFailed
}

func (w Widget) plan(t widgetdef.Tap, in TapRequest, now int64) (plan, string) {
	uses := func(done, undo, text, fields bool) bool {
		return (in.Done == nil || done) && (!in.Undo || undo) && (in.Text == "" || text) && (len(in.Fields) == 0 || fields)
	}
	switch t.Kind {
	case widgetdef.TapCheck:
		if !uses(true, true, false, false) || (in.Done == nil) == !in.Undo {
			return plan{}, ReasonInput
		}
		return w.check(t, in)
	case widgetdef.TapCount:
		if !uses(false, true, false, false) {
			return plan{}, ReasonInput
		}
		return w.count(t, in.Undo)
	case widgetdef.TapChoice:
		if !uses(false, false, false, false) {
			return plan{}, ReasonInput
		}
		base, at := w.cell(t.State)
		p := plan{already: at == t.Item, base: base, change: &change{Cell: t.State, Before: at, After: t.Item}, params: map[string]any{"chosen": t.Item}}
		if t.Action == widgetdef.ActionAnswer {
			p.answer = &WidgetAnswer{Block: w.named(t.State), ID: t.Item, Text: t.Label, At: now}
		}
		return p, ""
	case widgetdef.TapPrompt:
		text := strings.TrimSpace(in.Text)
		if !uses(false, false, true, false) || text == "" || !plainText(text) || utf8.RuneCountInString(text) > t.Max {
			return plan{}, ReasonInput
		}
		p := plan{params: map[string]any{"text": text}}
		if t.Action == widgetdef.ActionAnswer {
			p.answer = &WidgetAnswer{Block: t.Label, Text: text, At: now}
		}
		return p, ""
	case widgetdef.TapItem:
		if !uses(false, false, false, false) {
			return plan{}, ReasonInput
		}
		return plan{params: map[string]any{"id": t.Item}}, ""
	}
	if !uses(false, false, false, true) {
		return plan{}, ReasonInput
	}
	params, ok := FieldValues(t.Fields, in.Fields)
	if !ok {
		return plan{}, ReasonInput
	}
	return plan{params: params}, ""
}

// cell is the value of a cell as the maker wrote it and as it is shown.
func (w Widget) cell(key string) (base, now string) {
	now = written(w.Blocks)[key]
	if c, ok := w.state.Cells[key]; ok {
		return c.Base, now
	}
	return now, now
}

func (w Widget) check(t widgetdef.Tap, in TapRequest) (plan, string) {
	key := cellKey(t.State, t.Item)
	base, now := w.cell(key)
	after := ""
	if in.Undo {
		c, ok := w.state.Cells[key]
		if !ok || c.Prev == nil {
			return plan{}, ReasonNothing
		}
		after = *c.Prev
	} else {
		after = boolText(*in.Done)
	}
	return plan{already: after == now, base: base, undo: in.Undo, change: &change{Cell: key, Before: now, After: after}, params: map[string]any{"id": t.Item, "done": after == yes}}, ""
}

func (w Widget) count(t widgetdef.Tap, undo bool) (plan, string) {
	base, now := w.cell(t.State)
	from, ok := numOf(now)
	if !ok {
		return plan{}, ReasonLimit
	}
	delta := t.Step
	if undo {
		c, ok := w.state.Cells[t.State]
		if !ok || c.Prev == nil {
			return plan{}, ReasonNothing
		}
		before, ok := numOf(*c.Prev)
		if !ok {
			return plan{}, ReasonNothing
		}
		delta = rounded(before - from)
	}
	to := rounded(from + delta)
	if math.Abs(to) > widgetdef.MaxNumber || to == from {
		return plan{}, ReasonLimit
	}
	params := map[string]any{"delta": delta}
	if undo {
		params["undo"] = true
	}
	return plan{base: base, undo: undo, change: &change{Cell: t.State, Before: now, After: numText(to), Count: true}, params: params}, ""
}

func (w Widget) named(state string) string {
	i := slices.Index(widgetdef.StateKeys(w.Blocks), state)
	if i < 0 {
		return ""
	}
	if v, ok := w.Blocks[i].(*widgetdef.Choice); ok {
		if v.ID != "" {
			return v.ID
		}
		return v.Label
	}
	return ""
}

func plainText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
}

// FieldValues reads the values of a button's fields: only fields the button has, each of its kind and within its bounds.
func FieldValues(defs []widgetdef.Field, in map[string]json.RawMessage) (map[string]any, bool) {
	out := map[string]any{}
	for name := range in {
		if !slices.ContainsFunc(defs, func(f widgetdef.Field) bool { return f.Name == name }) {
			return nil, false
		}
	}
	for _, f := range defs {
		raw, given := in[f.Name]
		if given && string(raw) == "null" {
			given = false
		}
		if !given {
			if f.Required {
				return nil, false
			}
			continue
		}
		v, ok := fieldValue(f, raw)
		if !ok {
			return nil, false
		}
		out[f.Name] = v
	}
	return out, true
}

func fieldValue(f widgetdef.Field, raw json.RawMessage) (any, bool) {
	switch f.Kind {
	case "switch":
		var v bool
		ok := json.Unmarshal(raw, &v) == nil
		return v, ok
	case "number":
		var v float64
		if json.Unmarshal(raw, &v) != nil || f.Min != nil && v < *f.Min || f.Max != nil && v > *f.Max {
			return nil, false
		}
		return v, math.Abs(v) <= widgetdef.MaxNumber
	}
	var v string
	if json.Unmarshal(raw, &v) != nil || !plainText(v) {
		return nil, false
	}
	if f.Kind == "select" {
		return v, slices.ContainsFunc(f.Options, func(o widgetdef.FieldOption) bool { return o.Value == v }) || v == "" && !f.Required
	}
	most := float64(widgetdef.MaxTextLength)
	if f.MaxLength != nil {
		most = min(most, *f.MaxLength)
	}
	return v, float64(utf8.RuneCountInString(v)) <= most && (!f.Required || textcap.Line(v, 1) != "")
}

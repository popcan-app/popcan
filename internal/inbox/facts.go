package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	WarnPays         = "pays"
	WarnSends        = "sends"
	WarnDeletes      = "deletes"
	WarnOffline      = "offline"
	WarnInstructions = "instructions"
	WarnUnread       = "calendar-unread"
	WarnSigner       = "signer-changed"

	maxRights = 40
	maxFact   = 300
	maxQuote  = 1000
)

// InboxAsker is who asks, by what the server knows and not by what they call themselves.
type InboxAsker struct {
	Kind string `json:"kind" enum:"agent,skill,program,page,app,system"`
	ID   string `json:"id,omitempty" doc:"The skill, the token, the page, the package or the app on the server; empty for Popcan itself"`
}

type InboxRight struct {
	Name  string `json:"name" doc:"A need such as net or calendar.read, or host:<name> or app:<package>"`
	Skill string `json:"skill,omitempty" doc:"The skill that gets it"`
}

type InboxQuote struct {
	By   string `json:"by,omitempty"`
	Text string `json:"text"`
}

// Facts are the parts of a request that the panel shows and weighs one by one. None of them decides anything here.
type Facts struct {
	Effect   string       `json:"effect,omitempty"`
	Warning  string       `json:"warning,omitempty"`
	To       string       `json:"to,omitempty"`
	Quote    *InboxQuote  `json:"quote,omitempty"`
	Added    []InboxRight `json:"added,omitempty"`
	Kept     []InboxRight `json:"kept,omitempty"`
	Calendar string       `json:"calendar,omitempty"`
}

func (f Facts) clean() Facts {
	f.Effect, f.To = textcap.Line(f.Effect, maxFact), textcap.Line(f.To, maxFact)
	f.Added, f.Kept = f.Added[:min(len(f.Added), maxRights)], f.Kept[:min(len(f.Kept), maxRights)]
	if f.Quote != nil {
		q := InboxQuote{By: textcap.Line(f.Quote.By, maxTitle), Text: textcap.Clean(f.Quote.Text, maxQuote)}
		f.Quote = &q
		if q.Text == "" {
			f.Quote = nil
		}
	}
	return f
}

const (
	ResultDone    = "done"
	ResultFailed  = "failed"
	ResultNothing = "nothing"
	ResultAgain   = "again"
)

// InboxResult is what came of an answer.
type InboxResult struct {
	State  string `json:"state" enum:"done,failed,nothing,again" doc:"nothing: the answer changed nothing, since what it was about was settled or changed before; again: a later question of the same agent took its place"`
	At     int64  `json:"at"`
	Reason string `json:"reason,omitempty"`
	Thread string `json:"thread,omitempty" doc:"The conversation in Calls the message is in"`
	Mail   string `json:"mail,omitempty" doc:"The id of the send in Mail"`
}

// Report puts what came of an answer on the request the owner answered.
func (s *Service) Report(ctx context.Context, id string, res InboxResult) {
	if id == "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	res.At, res.Reason = s.now().Unix(), textcap.Line(res.Reason, maxFact)
	if _, err := s.q.InboxResult(ctx, db.InboxResultParams{Result: jsonOf(res), ID: id}); err != nil {
		s.log.Warn("the result of an answer was not kept", "item", id)
		return
	}
	if r, err := s.q.InboxGet(ctx, id); err == nil {
		s.chatChanged(r.Chat)
	}
}

// ErrNoEffect says that an answer was taken and changed nothing. The item keeps why.
var ErrNoEffect = errors.New("inbox: the answer changed nothing")

const settledBefore = "What it was about was settled or changed before you answered."

// NothingError is a Callback's own words for why an answer changed nothing.
type NothingError struct{ Why string }

func (e *NothingError) Error() string { return "inbox: " + e.Why }

func (s *Service) noEffect(ctx context.Context, id string, err error) error {
	why := settledBefore
	if own, ok := errors.AsType[*NothingError](err); ok {
		why = own.Why
	}
	s.Report(ctx, id, InboxResult{State: ResultNothing, Reason: why})
	return ErrNoEffect
}

// late says why a request takes no answer: it was taken back for a reason, or it is not waiting.
func (s *Service) late(ctx context.Context, id string) error {
	if r, err := s.q.InboxGet(ctx, id); err == nil && r.Status == StatusExpired && r.Result != "" {
		return ErrNoEffect
	}
	return ErrNotPending
}

// TakeBackAll is TakeBack for everything of an asker that still waits, of one ref unless that is empty. The asker hears nothing.
func (s *Service) TakeBackAll(ctx context.Context, asker, ref, why string) {
	rows, err := s.q.InboxPendingOf(ctx, db.InboxPendingOfParams{Asker: asker, Ref: ref})
	if err != nil {
		s.log.Warn("requests that ended stay open", "asker", asker)
		return
	}
	for _, r := range rows {
		if n, err := s.q.InboxClose(ctx, db.InboxCloseParams{Status: StatusExpired, AnsweredIn: InChange, Now: s.now().Unix(), ID: r.ID}); err == nil && n == 1 {
			s.Report(ctx, r.ID, InboxResult{State: ResultNothing, Reason: why})
		}
	}
}

const (
	InPanel   = "panel"
	InClient  = "client"
	InSetting = "setting"
	InChange  = "change"
	InCode    = "code"
)

type answeredInKey struct{}

// In says where the owner answers.
func In(ctx context.Context, place string) context.Context {
	return context.WithValue(ctx, answeredInKey{}, place)
}

func answeredIn(ctx context.Context) string {
	v, _ := ctx.Value(answeredInKey{}).(string)
	return v
}

func askerOf(r db.InboxItem) InboxAsker {
	key := r.SenderKey
	if pkg, ok := strings.CutPrefix(key, "app:"); ok {
		return InboxAsker{Kind: "app", ID: pkg}
	}
	if app, ok := strings.CutPrefix(key, PostsKey); ok {
		return InboxAsker{Kind: "app", ID: app}
	}
	if page, ok := strings.CutPrefix(key, agentdata.KindPage+":"); ok {
		return InboxAsker{Kind: "page", ID: page}
	}
	from, rest, _ := strings.Cut(key, ":")
	asks := from == "agent" || from == "mail" || from == "numbers" && strings.HasPrefix(rest, "token:")
	if asks {
		key = rest
	}
	for _, k := range []struct{ prefix, kind string }{{"skill:", "skill"}, {"token:", "program"}, {"token-", "program"}, {"agent:", "agent"}, {"agent-", "agent"}} {
		if id, ok := strings.CutPrefix(key, k.prefix); ok && id != "" {
			if k.prefix == "token-" {
				id = strings.Replace(id, "tok-", "tok_", 1)
			}
			if k.kind == "program" && !strings.HasPrefix(id, "tok_") {
				return InboxAsker{Kind: "agent", ID: id}
			}
			return InboxAsker{Kind: k.kind, ID: id}
		}
	}
	switch {
	case r.Source != "agent" || !asks:
	case from == "agent":
		return InboxAsker{Kind: "agent", ID: key}
	default:
		return InboxAsker{Kind: "agent"}
	}
	return InboxAsker{Kind: "system"}
}

func (s *Service) nameTasks(ctx context.Context, items []InboxItem) {
	names := map[string]string{}
	for i, it := range items {
		if it.TaskID == "" || it.Task != "" {
			continue
		}
		name, known := names[it.TaskID]
		if !known {
			if t, err := s.q.GetTask(ctx, it.TaskID); err == nil {
				name = t.Name
			}
			names[it.TaskID] = name
		}
		items[i].Task = name
	}
}

// Settle closes what an asker put with ref after it was settled without a tap on the card, as if the owner had picked the
// option among answers. The asker hears nothing.
func (s *Service) Settle(ctx context.Context, asker, ref, status string, answers ...string) {
	rows, err := s.q.InboxPendingRef(ctx, db.InboxPendingRefParams{Asker: asker, Ref: ref})
	if err != nil {
		s.log.Warn("settled requests stay open", "asker", asker)
		return
	}
	for _, r := range rows {
		answer := ""
		for _, o := range toItem(r).Options {
			if slices.Contains(answers, o) {
				answer = o
			}
		}
		n, err := s.q.InboxClose(ctx, db.InboxCloseParams{Status: status, Answer: answer, AnsweredIn: InChange, Now: s.now().Unix(), ID: r.ID})
		if err != nil {
			s.log.Warn("a settled request stays open", "item", r.ID)
		} else if n == 1 {
			s.chatChanged(r.Chat)
		}
	}
}

func resultOf(r db.InboxItem) *InboxResult {
	if r.Result == "" {
		return nil
	}
	var res InboxResult
	if json.Unmarshal([]byte(r.Result), &res) != nil {
		return nil
	}
	return &res
}

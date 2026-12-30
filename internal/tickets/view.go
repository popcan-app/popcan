package tickets

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/contracts/bundle"
	wire "github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/link/locales"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	stateRefused = "refused"
	stateUnknown = "unknown"
	stateOther   = "other"

	StatusOnItsWay = "on-its-way"
	StatusArrived  = "arrived"
	StatusRefused  = "refused"
	StatusStopped  = "stopped"
	StatusUnknown  = "unknown"
)

type TicketHelp struct {
	Shown       bool            `json:"shown" doc:"Whether Help stands in the menu. The topics payment and security can be reached without it"`
	Link        string          `json:"link" enum:"on,off,no-id,merged,removed,deleting,held" doc:"off: this server was started without popcan.app; merged, removed: popcan.app takes no letters of this ID any more; deleting: the owner asked for the deletion of the ID; held: a server made from a backup waits for the word whether it is the main one"`
	Mode        string          `json:"mode,omitempty" enum:"open,running,help" doc:"Missing while popcan.app shows no help"`
	Line        string          `json:"line,omitempty" doc:"What popcan.app says about the mode, plain text"`
	Topics      []TicketTopic   `json:"topics"`
	Limits      TicketLimits    `json:"limits"`
	Articles    []TicketArticle `json:"articles"`
	Talks       []TicketTalk    `json:"talks" doc:"Open ones first, then the newest change first"`
	Unread      int             `json:"unread" doc:"Messages of support the owner has not seen"`
	OnTheirWay  int             `json:"onTheirWay" doc:"Letters popcan.app does not have yet. Ask before the ID is replaced, forgotten or deleted"`
	Draft       *TicketDraft    `json:"draft,omitempty"`
	NoNewsSince int64           `json:"noNewsSince,omitempty" doc:"Since when popcan.app gave no answer that can be read, once that is a day"`
	ClockWrong  bool            `json:"clockWrong" doc:"popcan.app refused the last request because of the clock of this server"`
	Version     string          `json:"version" doc:"What about.version sends along"`
}

type TicketTopic struct {
	ID       string `json:"id" enum:"phone,sign-in,address,agents,calls,apps,payment,security,other"`
	MayWrite bool   `json:"mayWrite"`
	Why      string `json:"why,omitempty" enum:"mode,active,day,off,no-id,merged,deleting,removed,no-key,update" doc:"Why no ticket can be opened; update: this Popcan is too old to write"`
}

type TicketLimits struct {
	Active     int `json:"active"`
	Unanswered int `json:"unanswered"`
	PerDay     int `json:"perDay"`
	Text       int `json:"text" doc:"Bytes a text may take as JSON, without its quotes"`
}

type TicketArticle struct {
	ID    string `json:"id"`
	Topic string `json:"topic" enum:"phone,sign-in,address,agents,calls,apps,payment,security,other"`
	Title string `json:"title"`
	Body  string `json:"body" doc:"Plain text with line breaks"`
}

type TicketTalk struct {
	Ticket      string `json:"ticket"`
	Number      string `json:"number"`
	Topic       string `json:"topic" enum:"phone,sign-in,address,agents,calls,apps,payment,security,other"`
	Ours        bool   `json:"ours" doc:"popcan.app began it"`
	State       string `json:"state" enum:"sending,refused,unknown,waits-us,waits-you,closed,deleted,other" doc:"sending: popcan.app has not shown it yet; refused: no text was taken; unknown: nobody said within 30 days whether it arrived; other: show no state"`
	ClosedBy    string `json:"closedBy,omitempty" enum:"you,us,time,lost,unknown" doc:"Who closed or deleted it; lost: popcan.app no longer has this talk"`
	Closing     bool   `json:"closing" doc:"The owner closed it and popcan.app does not know yet"`
	ReopenUntil int64  `json:"reopenUntil,omitempty"`
	MayWrite    bool   `json:"mayWrite"`
	Why         string `json:"why,omitempty" enum:"mode,active,day,unanswered,closed,deleted,off,no-id,merged,deleting,removed,no-key,update"`
	ChangedAt   int64  `json:"changedAt"`
	Unread      int    `json:"unread"`
	Missing     bool   `json:"missing" doc:"Older messages of support are not on this server, the export of the ID has them"`
	Elsewhere   bool   `json:"elsewhere" doc:"The owner's texts were written on another server with this ID, or before a backup that was restored"`
}

type TicketConversation struct {
	TicketTalk
	Entries []TicketEntry `json:"entries" doc:"Texts of both sides, oldest first"`
}

type TicketEntry struct {
	ID     string       `json:"id"`
	From   string       `json:"from" enum:"you,support"`
	At     int64        `json:"at"`
	Text   string       `json:"text" doc:"Plain text with line breaks; an address in it is no link"`
	Status string       `json:"status,omitempty" enum:"on-its-way,arrived,refused,stopped,unknown" doc:"Only for the owner's texts. refused and stopped can be used again"`
	Why    string       `json:"why,omitempty" enum:"active,day,unanswered,mode,blocked,closed,deleted,date,kind,edge,unknown" doc:"Why it was refused"`
	About  *TicketAbout `json:"about,omitempty"`
}

type TicketAbout struct {
	Version  string        `json:"version,omitempty" maxLength:"64"`
	Articles []string      `json:"articles,omitempty" maxItems:"10" doc:"Articles that did not help"`
	Checks   []TicketCheck `json:"checks,omitempty" maxItems:"20"`
}

type TicketCheck struct {
	ID     string `json:"id" maxLength:"64"`
	Result string `json:"result" enum:"ok,warn,fail"`
}

type TicketDraft struct {
	Topic  string       `json:"topic,omitempty" enum:"phone,sign-in,address,agents,calls,apps,payment,security,other"`
	Text   string       `json:"text,omitempty" maxLength:"32000"`
	About  *TicketAbout `json:"about,omitempty"`
	Opened []string     `json:"opened,omitempty" maxItems:"200" doc:"Articles the owner opened"`
}

func (a *TicketAbout) wire() *wire.About {
	if a == nil {
		return nil
	}
	out := &wire.About{Version: a.Version, Articles: a.Articles}
	for _, c := range a.Checks {
		out.Checks = append(out.Checks, wire.CheckResult{ID: c.ID, Result: c.Result})
	}
	return out
}

func aboutOf(a *wire.About) *TicketAbout {
	if a == nil {
		return nil
	}
	out := &TicketAbout{Version: a.Version, Articles: a.Articles}
	for _, c := range a.Checks {
		out.Checks = append(out.Checks, TicketCheck{ID: c.ID, Result: c.Result})
	}
	return out
}

// Overview is the page Help. It asks popcan.app for news too, which are there at a later call.
func (s *Service) Overview(ctx context.Context, locale string) (TicketHelp, error) {
	now := s.now()
	var draft *Draft
	a, err := s.all(ctx, func(q *db.Queries, _ all) error {
		var err error
		draft, err = readDraft(ctx, q)
		return err
	})
	if err != nil {
		return TicketHelp{}, err
	}
	s.Look()
	out := TicketHelp{
		Shown: a.help.Shows(now, a.standing(now)), Link: s.linkWord(ctx, a), ClockWrong: a.box.ClockWrong == 1, Version: s.o.Version,
		Topics: []TicketTopic{}, Articles: []TicketArticle{}, Talks: []TicketTalk{}, NoNewsSince: a.noNews(now),
		Limits: TicketLimits{Text: wire.MaxText},
	}
	for _, topic := range bundle.Topics() {
		why := a.mayOpen(topic, now)
		out.Topics = append(out.Topics, TicketTopic{ID: topic, MayWrite: why == "", Why: why})
	}
	if h := a.help; h != nil {
		out.Mode = h.Mode
		out.Limits.Active, out.Limits.Unanswered, out.Limits.PerDay = h.Limits.Active, h.Limits.Unanswered, h.Limits.PerDay
		out.Line, _ = locales.Pick(h.Line, locale, func(v string) bool { return v != "" })
		for _, art := range h.Articles {
			if t, ok := locales.Pick(art.Texts, locale, func(v bundle.ArticleText) bool { return v.Title != "" }); ok {
				out.Articles = append(out.Articles, TicketArticle{ID: art.ID, Topic: art.Topic, Title: t.Title, Body: t.Body})
			}
		}
	}
	for _, t := range a.threads {
		talk := a.talk(t, now)
		out.Unread += talk.Unread
		out.Talks = append(out.Talks, talk)
	}
	slices.SortFunc(out.Talks, func(x, y TicketTalk) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(y.ChangedAt, x.ChangedAt), cmp.Compare(x.Ticket, y.Ticket))
	})
	for _, l := range a.letters {
		if onItsWay(l, now) {
			out.OnTheirWay++
		}
	}
	if draft != nil {
		out.Draft = &TicketDraft{Topic: draft.Topic, Text: draft.Text, About: aboutOf(draft.About), Opened: draft.Opened}
	}
	return out, nil
}

// Unread counts the messages of support the owner has not seen.
func (s *Service) Unread(ctx context.Context) int {
	a, err := s.all(ctx, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, m := range a.messages {
		n += int(1 - m.Seen)
	}
	return n
}

func (s *Service) linkWord(ctx context.Context, a all) string {
	switch {
	case !a.on:
		return "off"
	case a.box.PopID == "":
		return "no-id"
	case a.deleting:
		return "deleting"
	case a.box.Stopped == stoppedMerged:
		return "merged"
	case a.box.Stopped == stoppedDeleted:
		return "removed"
	case s.o.Held(ctx):
		return "held"
	}
	return "on"
}

func rank(t TicketTalk) int {
	switch t.State {
	case wire.StateClosed, wire.StateDeleted, stateRefused, stateUnknown:
		return 1
	}
	return 0
}

// noNews says since when, once a wanted box is missing for a day. A server that looks only once a day may miss one look.
func (a all) noNews(now time.Time) int64 {
	b := a.box
	if !a.on || a.deleting || b.WantedAt == 0 || b.Stopped != "" || b.Found == foundOK && b.BoxHold == 0 {
		return 0
	}
	limit := 2 * day
	if b.Found != foundOK || slices.ContainsFunc(a.threads, func(t db.TicketThread) bool { return isOpen(t.State) || t.State == sending }) {
		limit = day
	}
	since := max(b.GoodAt, b.WantedAt)
	if now.Before(time.Unix(since, 0).Add(limit)) {
		return 0
	}
	return since
}

func (a all) talk(t db.TicketThread, now time.Time) TicketTalk {
	out := TicketTalk{
		Ticket: t.Ticket, Number: wire.Number(t.Ticket), Topic: t.Topic, Ours: t.Ours == 1, State: t.State, ClosedBy: t.ClosedBy,
		Closing: a.closing(t.Ticket, now) && t.State != wire.StateClosed && t.State != wire.StateDeleted, ReopenUntil: t.ReopenUntil, ChangedAt: t.ClosedAt,
	}
	texts := a.texts(t.Ticket)
	for _, l := range texts {
		out.ChangedAt = max(out.ChangedAt, l.At)
	}
	held := 0
	for _, m := range a.messages {
		if m.Ticket == t.Ticket {
			held++
			out.Unread += int(1 - m.Seen)
			out.ChangedAt = max(out.ChangedAt, m.At)
		}
	}
	deleted := t.State == wire.StateDeleted
	out.Missing = !deleted && int(t.Said) > held
	out.Elsewhere = !deleted && t.Ours == 0 && len(texts) == 0
	switch {
	case t.State == "":
		out.State = stateOther
	case t.State == sending && a.any(t.Ticket, func(l db.TicketLetter) bool { return alive(l, now) }):
	case t.State == sending && a.any(t.Ticket, func(l db.TicketLetter) bool { return l.Why == "" }):
		out.State = stateUnknown
	case t.State == sending:
		out.State = stateRefused
	}
	if (t.State == wire.StateClosed || deleted) && t.ClosedBy == "" {
		out.ClosedBy = "unknown"
	}
	out.Why = a.mayWrite(t, now)
	out.MayWrite = out.Why == ""
	return out
}

func (a all) status(l db.TicketLetter, now time.Time) (status, why string) {
	switch {
	case l.Why != "":
		return StatusRefused, l.Why
	case l.Listed == 1:
		return StatusArrived, ""
	case a.box.Stopped != "":
		return StatusStopped, ""
	case !onItsWay(l, now):
		return StatusUnknown, ""
	}
	return StatusOnItsWay, ""
}

// Talk is one talk with its texts. What it shows counts as seen.
func (s *Service) Talk(ctx context.Context, ticket string) (TicketConversation, error) {
	now := s.now()
	var out TicketConversation
	unseen := false
	_, err := s.all(ctx, func(q *db.Queries, a all) error {
		t, ok := a.thread(ticket)
		if !ok {
			return ErrNotFound
		}
		messages, err := q.TicketMessageOf(ctx, ticket)
		if err != nil {
			return err
		}
		out = TicketConversation{TicketTalk: a.talk(t, now), Entries: []TicketEntry{}}
		unseen, out.Unread = out.Unread > 0, 0
		for _, m := range messages {
			out.Entries = append(out.Entries, TicketEntry{ID: m.ID, From: "support", At: m.At, Text: m.Text})
		}
		for _, l := range a.texts(ticket) {
			e := TicketEntry{ID: l.ID, From: "you", At: l.At, Text: l.Text}
			e.Status, e.Why = a.status(l, now)
			if l.About != "" {
				var about wire.About
				if err := json.Unmarshal([]byte(l.About), &about); err != nil {
					return err
				}
				e.About = aboutOf(&about)
			}
			out.Entries = append(out.Entries, e)
		}
		slices.SortStableFunc(out.Entries, func(x, y TicketEntry) int { return cmp.Compare(x.At, y.At) })
		t.ReadAt = now.Unix()
		return errors.Join(q.TicketMessageSeen(ctx, ticket), q.TicketThreadPut(ctx, db.TicketThreadPutParams(t)))
	})
	if err == nil && unseen {
		s.tell(ctx, false)
	}
	return out, err
}

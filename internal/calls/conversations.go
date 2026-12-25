package calls

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	EventSMS  = "sms"
	EventCall = "call"

	DropMessages = "messages"
	DropAll      = "all"

	maxPreview    = 200
	previewBefore = 24
	// placeAt and placeID are where the time ends and the id starts in a place; between them is the order in a second.
	placeAt = 12
	placeID = 24
)

var placeForm = regexp.MustCompile(`^[0-9]{24}t[cs]_[A-Za-z0-9_-]{1,60}$`)

type ConversationSMS struct {
	Direction string `json:"direction" enum:"in,out"`
	Text      string `json:"text" doc:"In the list cut short, and empty when a filter or a search found a message with a code"`
	Code      string `json:"code,omitempty" doc:"Only in a conversation, never in the list"`
	HasCode   bool   `json:"hasCode"`
	Lure      bool   `json:"lure" doc:"It looks like phishing"`
	Blocked   string `json:"blocked,omitempty" enum:"blocked,spam" doc:"Why it was put aside: the owner blocked the number, or it is likely spam"`
	Status    string `json:"status,omitempty" enum:"failed,partial,unsure" doc:"An outgoing message that did not go out whole; unsure means that nobody knows"`
}

type ConversationEvent struct {
	ID   string           `json:"id"`
	Kind string           `json:"kind" enum:"sms,call"`
	At   int64            `json:"at"`
	SMS  *ConversationSMS `json:"sms,omitempty"`
	Call *CallRecord      `json:"call,omitempty" doc:"In the list without the waveform, and without words from a call with a code"`
}

type Conversation struct {
	ID      string `json:"id" doc:"The SMS conversation, or the first call when there are no messages; it changes when that comes or goes, the id of any message or call in it keeps working"`
	Line    string `json:"line"`
	Peer    string `json:"peer" doc:"anonymous for callers that hide their number"`
	Name    string `json:"name,omitempty"`
	Thread  string `json:"thread,omitempty" doc:"The SMS conversation, for a draft; missing without messages"`
	Unread  int    `json:"unread" doc:"SMS not read, missed calls and voicemail not seen"`
	Blocked bool   `json:"blocked" doc:"The owner blocked the number"`
	Lure    bool   `json:"lure" doc:"A message in it looks like phishing"`
}

type ConversationRow struct {
	Conversation
	Event ConversationEvent `json:"event" doc:"The newest event that is not from a blocked number, or the newest one that fits the filter and the search"`
}

type ConversationList struct {
	Items []ConversationRow `json:"items"`
	Next  string            `json:"next,omitempty"`
}

type ConversationDetail struct {
	Conversation
	Messages int                 `json:"messages" doc:"How many messages it has in all"`
	Calls    int                 `json:"calls" doc:"How many calls it has in all"`
	Events   []ConversationEvent `json:"events" doc:"Oldest first"`
	Older    string              `json:"older,omitempty" doc:"For before: there is more in front of this page"`
	Newer    string              `json:"newer,omitempty" doc:"For after: there is more behind this page"`
}

type ConversationsInput struct {
	Line, Filter, Query, Cursor string
	Limit                       int
}

type ConversationInput struct {
	ID, At, Before, After string
	Limit                 int
}

// talkKey names a conversation: one line and one other number.
type talkKey struct{ line, peer string }

func placeOf(cursor string) (string, bool) {
	return cursor, cursor == "" || placeForm.MatchString(cursor)
}

func placeOfCall(r db.TelCall) string {
	at := strconv.FormatInt(max(r.At, 0), 10)
	return strings.Repeat("0", max(placeAt-len(at), 0)) + at + strings.Repeat("0", placeID-placeAt) + r.ID
}

// Conversations lists messages and calls together, one row for each other number on each line.
func (s *Service) Conversations(ctx context.Context, in ConversationsInput) (ConversationList, error) {
	switch in.Filter {
	case "all":
		in.Filter = ""
	case "", "unread", "missed", "voicemail", "task", "blocked":
	default:
		return ConversationList{}, ErrInvalid
	}
	before, ok := placeOf(in.Cursor)
	if !ok || !textcap.Valid(in.Query, MaxQuery) {
		return ConversationList{}, ErrInvalid
	}
	limit := page.Limit(in.Limit)
	names := s.names(ctx)
	needle := fold(strings.TrimSpace(in.Query))
	found := in.Filter != "" || needle != ""
	var rows []db.ConversationFindRow
	var err error
	if found {
		rows, err = s.st.Q.ConversationFind(ctx, db.ConversationFindParams{
			Before: before, Lim: int64(limit + 1), Line: in.Line, Filter: in.Filter, Needle: needle, Digits: digitsOf(needle), Peers: peersNamed(names, needle),
		})
	} else {
		var last []db.ConversationRecentRow
		last, err = s.st.Q.ConversationRecent(ctx, db.ConversationRecentParams{Before: before, Lim: int64(limit + 1), Line: in.Line})
		for _, r := range last {
			rows = append(rows, db.ConversationFindRow(r))
		}
	}
	if err != nil {
		return ConversationList{}, err
	}
	out := ConversationList{Items: make([]ConversationRow, 0, min(len(rows), limit))}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = rows[limit-1].Place
	}
	places := make([]string, 0, len(rows))
	for _, r := range rows {
		places = append(places, r.Place)
	}
	blocked := s.blockedSet(ctx)
	events, err := s.events(ctx, places, names, blocked, needle)
	if err != nil {
		return ConversationList{}, err
	}
	for _, r := range rows {
		e, ok := events[r.Place[placeID:]]
		if !ok {
			continue
		}
		c, err := s.conversation(ctx, talkKey{r.LineID, r.Peer}, names, blocked)
		if err != nil {
			return ConversationList{}, err
		}
		out.Items = append(out.Items, ConversationRow{Conversation: c, Event: preview(e, needle, found)})
	}
	return out, nil
}

// preview is an event as a list shows it: short, without the code of a message, and a call with a code without its words.
func preview(e ConversationEvent, needle string, found bool) ConversationEvent {
	if e.SMS != nil {
		m := *e.SMS
		m.Code = ""
		m.Text = excerpt(textcap.Line(m.Text, telephony.MaxText), needle)
		if found && m.HasCode {
			m.Text = ""
		}
		e.SMS = &m
	}
	if e.Call != nil {
		c := *e.Call
		if c.Waited {
			c.Transcript = nil
		}
		if c.Media != nil {
			m := *c.Media
			m.Peaks, m.Them, m.You = []float64{}, nil, nil
			c.Media = &m
		}
		e.Call = &c
	}
	return e
}

func excerpt(text, needle string) string {
	runes := []rune(text)
	from := 0
	if at := strings.Index(fold(text), needle); needle != "" && at > 0 {
		from = max(utf8.RuneCountInString(fold(text)[:at])-previewBefore, 0)
		from = min(from, len(runes))
	}
	to := min(from+maxPreview, len(runes))
	out := strings.TrimSpace(string(runes[from:to]))
	if from > 0 {
		out = "…" + out
	}
	if to < len(runes) {
		out += "…"
	}
	return out
}

func (s *Service) conversation(ctx context.Context, t talkKey, names map[string]string, blocked map[string]bool) (Conversation, error) {
	h, err := s.st.Q.ConversationHead(ctx, db.ConversationHeadParams{Line: t.line, Peer: t.peer})
	if err != nil {
		return Conversation{}, err
	}
	name, _ := nameOf(names, t.peer)
	id := h.Thread
	if id == "" {
		id = h.FirstCall
	}
	return Conversation{
		ID: id, Line: t.line, Peer: t.peer, Name: name, Thread: h.Thread, Unread: int(h.Unread + h.Unseen), Lure: h.Lure == 1,
		Blocked: blocked[t.peer] || blocked[telephony.Normalize(t.peer)],
	}, nil
}

// events reads the messages and calls at places, by their ids.
func (s *Service) events(ctx context.Context, places []string, names map[string]string, blocked map[string]bool, needle string) (map[string]ConversationEvent, error) {
	var texts, calls []string
	for _, p := range places {
		if id := p[placeID:]; strings.HasPrefix(id, "tc_") {
			calls = append(calls, id)
		} else {
			texts = append(texts, id)
		}
	}
	out := make(map[string]ConversationEvent, len(places))
	if len(texts) > 0 {
		rows, err := s.st.Q.ConversationMessages(ctx, texts)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.ID] = ConversationEvent{ID: r.ID, Kind: EventSMS, At: r.At, SMS: &ConversationSMS{
				Direction: r.Direction, Text: r.Text, Code: r.Code, HasCode: r.Code != "", Lure: r.Lure == 1, Blocked: r.BlockedReason, Status: r.Status,
			}}
		}
	}
	if len(calls) > 0 {
		rows, err := s.st.Q.ConversationCalls(ctx, calls)
		if err != nil {
			return nil, err
		}
		written := s.briefs(ctx, rows, needle)
		for _, r := range rows {
			c := s.toCall(r, names, blocked)
			c.Transcript = written[r.ID]
			out[r.ID] = ConversationEvent{ID: r.ID, Kind: EventCall, At: r.At, Call: &c}
		}
	}
	return out, nil
}

// talkOf finds the conversation of an SMS conversation, a message or a call, and the place of the message or call.
func (s *Service) talkOf(ctx context.Context, id string) (talkKey, string, error) {
	var t talkKey
	var place string
	var err error
	switch {
	case strings.HasPrefix(id, "tc_"):
		var r db.TelCall
		r, err = s.st.Q.CallLogGet(ctx, id)
		t, place = talkKey{r.LineID, r.Peer}, placeOfCall(r)
	case strings.HasPrefix(id, "ts_"):
		var r db.ConversationOfMessageRow
		r, err = s.st.Q.ConversationOfMessage(ctx, id)
		t, place = talkKey{r.LineID, r.Peer}, r.Place
	default:
		var r db.TelThread
		r, err = s.st.Q.TelThreadGet(ctx, id)
		t = talkKey{r.LineID, r.Peer}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return talkKey{}, "", ErrNotFound
	}
	return t, place, err
}

// Conversation reads one page: the newest events, the ones before or after a place, or the ones around an event.
func (s *Service) Conversation(ctx context.Context, in ConversationInput) (ConversationDetail, error) {
	before, ok := placeOf(in.Before)
	after, ok2 := placeOf(in.After)
	if !ok || !ok2 || before != "" && after != "" || in.At != "" && before+after != "" {
		return ConversationDetail{}, ErrInvalid
	}
	t, _, err := s.talkOf(ctx, in.ID)
	if err != nil {
		return ConversationDetail{}, err
	}
	names, blocked := s.names(ctx), s.blockedSet(ctx)
	head, err := s.conversation(ctx, t, names, blocked)
	if err != nil {
		return ConversationDetail{}, err
	}
	limit := page.Limit(in.Limit)
	older := func(before string, n int) (places []string, more bool, err error) {
		places, err = s.st.Q.ConversationBefore(ctx, db.ConversationBeforeParams{Thread: head.Thread, Line: t.line, Peer: t.peer, Before: before, Lim: int64(n + 1)})
		if len(places) > n {
			places, more = places[:n], true
		}
		slices.Reverse(places)
		return places, more, err
	}
	from := func(first string, n int) (places []string, more bool, err error) {
		places, err = s.st.Q.ConversationFrom(ctx, db.ConversationFromParams{Thread: head.Thread, Line: t.line, Peer: t.peer, First: first, Lim: int64(n + 1)})
		if len(places) > n {
			places, more = places[:n], true
		}
		return places, more, err
	}
	var places []string
	var hasOlder, hasNewer bool
	switch {
	case in.At != "":
		at, place, err := s.talkOf(ctx, in.At)
		if err != nil || place == "" || at != t {
			return ConversationDetail{}, ErrNotFound
		}
		front, more, err := older(place, limit/2)
		if err != nil {
			return ConversationDetail{}, err
		}
		back, moreBehind, err := from(place, limit-len(front))
		if err != nil {
			return ConversationDetail{}, err
		}
		places, hasOlder, hasNewer = slices.Concat(front, back), more, moreBehind
	case after != "":
		places, hasNewer, err = from(after+"~", limit)
		hasOlder = true
	default:
		places, hasOlder, err = older(before, limit)
		hasNewer = before != ""
	}
	if err != nil {
		return ConversationDetail{}, err
	}
	n, err := s.st.Q.ConversationCounts(ctx, db.ConversationCountsParams{Thread: head.Thread, Line: t.line, Peer: t.peer})
	if err != nil {
		return ConversationDetail{}, err
	}
	events, err := s.events(ctx, places, names, blocked, "")
	if err != nil {
		return ConversationDetail{}, err
	}
	out := ConversationDetail{Conversation: head, Messages: int(n.Messages), Calls: int(n.Calls), Events: make([]ConversationEvent, 0, len(places))}
	for _, p := range places {
		if e, ok := events[p[placeID:]]; ok {
			out.Events = append(out.Events, e)
		}
	}
	if len(places) > 0 {
		if hasOlder {
			out.Older = places[0]
		}
		if hasNewer {
			out.Newer = places[len(places)-1]
		}
	}
	return out, nil
}

// MarkConversation marks everything in a conversation seen, or the conversation as not seen.
func (s *Service) MarkConversation(ctx context.Context, id string, unread bool) error {
	t, _, err := s.talkOf(ctx, id)
	if err != nil {
		return err
	}
	return s.st.Tx(ctx, func(q *db.Queries) error {
		h, err := q.ConversationHead(ctx, db.ConversationHeadParams{Line: t.line, Peer: t.peer})
		if err != nil {
			return err
		}
		if !unread {
			if h.Thread != "" {
				if _, err := q.TelThreadSetUnread(ctx, db.TelThreadSetUnreadParams{Unread: 0, ID: h.Thread}); err != nil {
					return err
				}
			}
			if err := q.ConversationSeen(ctx, db.ConversationSeenParams{LineID: t.line, Peer: t.peer}); err != nil {
				return err
			}
			return inbox.CloseEvents(ctx, q, h.Thread, s.now())
		}
		if h.Unread+h.Unseen > 0 {
			return nil
		}
		if h.Shown == 1 {
			_, err := q.TelThreadSetUnread(ctx, db.TelThreadSetUnreadParams{Unread: 1, ID: h.Thread})
			return err
		}
		n, err := q.ConversationUnsee(ctx, db.ConversationUnseeParams{Line: t.line, Peer: t.peer})
		if err == nil && n == 0 {
			err = ErrInvalid
		}
		return err
	})
}

// DropConversation deletes the messages of a conversation, and with DropAll its calls with their sound and text too.
func (s *Service) DropConversation(ctx context.Context, id, what string) error {
	if what == "" {
		what = DropMessages
	}
	if what != DropMessages && what != DropAll {
		return ErrInvalid
	}
	t, _, err := s.talkOf(ctx, id)
	if err != nil {
		return err
	}
	if what == DropAll && s.talking(t) {
		return ErrBusy
	}
	now := s.now()
	since := now.Add(-telephony.Relisted).Unix()
	var calls []string
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		h, err := q.ConversationHead(ctx, db.ConversationHeadParams{Line: t.line, Peer: t.peer})
		if err != nil {
			return err
		}
		if h.Thread != "" {
			if err := q.TelGoneThread(ctx, db.TelGoneThreadParams{At: now.Unix(), Thread: h.Thread, Since: since}); err != nil {
				return err
			}
			if _, err := q.TelThreadDelete(ctx, h.Thread); err != nil {
				return err
			}
			l, err := q.TelLineGet(ctx, t.line)
			if err != nil {
				return err
			}
			if err := inbox.ForgetConversation(ctx, q, l.Number, t.peer); err != nil {
				return err
			}
		} else if what == DropMessages {
			return ErrNotFound
		}
		if what == DropAll {
			if err := q.TelGoneCalls(ctx, db.TelGoneCallsParams{At: now.Unix(), Line: t.line, Peer: t.peer, Since: since}); err != nil {
				return err
			}
			if calls, err = q.ConversationDropCalls(ctx, db.ConversationDropCallsParams{LineID: t.line, Peer: t.peer}); err != nil {
				return err
			}
		}
		return s.forgetTraces(ctx, q)
	})
	if err != nil {
		return err
	}
	for _, c := range calls {
		s.stopWriting(c)
		s.removeMedia(c)
	}
	s.log.Info("conversation deleted", "line", t.line, "calls", len(calls))
	return nil
}

// forgetTraces takes what was made of deleted messages and calls: their codes and their messages in Inbox.
func (s *Service) forgetTraces(ctx context.Context, q *db.Queries) error {
	if err := q.SignalsForget(ctx); err != nil {
		return err
	}
	return inbox.CloseEvents(ctx, q, "", s.now())
}

func (s *Service) talking(t talkKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.live {
		if c.line == t.line && (samePeer(c.peer, t.peer) || c.peer == "" && t.peer == anonymous) {
			return true
		}
	}
	return false
}

func registerConversations(s *api.Server, svc *Service) {
	api.Register(s, op("conversations-list", http.MethodGet, "/api/v1/conversations", "SMS and calls together, one row for each number on each line, newest first", "numbers.read"),
		func(ctx context.Context, in *struct {
			Line   string `query:"line" maxLength:"64"`
			Filter string `query:"filter" enum:"all,unread,missed,voicemail,task,blocked" required:"false" doc:"Rows show the newest event that fits; likely spam is in blocked and all, what a blocked number sent only in blocked"`
			Q      string `query:"q" maxLength:"100" doc:"Text in names, numbers, messages and transcripts"`
			Cursor string `query:"cursor" maxLength:"100"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body ConversationList }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Conversations(ctx, ConversationsInput{Line: in.Line, Filter: in.Filter, Query: in.Q, Cursor: in.Cursor, Limit: in.Limit})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ConversationList }{Body: l}, nil
		})
	api.Register(s, op("conversations-get", http.MethodGet, "/api/v1/conversations/{id}", "The SMS and calls with one number on one line; the id of any message or call in it works too", "numbers.read"),
		func(ctx context.Context, in *struct {
			ID     string `path:"id" maxLength:"64"`
			At     string `query:"at" maxLength:"64" doc:"The id of a message or call: the page around it"`
			Before string `query:"before" maxLength:"100" doc:"older of another page"`
			After  string `query:"after" maxLength:"100" doc:"newer of another page"`
			Limit  int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body ConversationDetail }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			c, err := svc.Conversation(ctx, ConversationInput{ID: in.ID, At: in.At, Before: in.Before, After: in.After, Limit: in.Limit})
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ConversationDetail }{Body: c}, nil
		})
	api.Register(s, op("conversations-update", http.MethodPatch, "/api/v1/conversations/{id}", "Mark the messages, missed calls and voicemail of a conversation seen, or the conversation unread", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			Body struct {
				Unread bool `json:"unread"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.MarkConversation(ctx, in.ID, in.Body.Unread))
		})
	api.Register(s, op("conversations-delete", http.MethodDelete, "/api/v1/conversations/{id}", "Delete the messages of a conversation, or also its calls, recordings and voicemail", "numbers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"64"`
			What string `query:"what" enum:"messages,all" required:"false" doc:"messages without a choice"`
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.DropConversation(ctx, in.ID, in.What))
		})
}

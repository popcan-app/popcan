package inbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("inbox: not found")
	ErrNotPending  = errors.New("inbox: not waiting for an answer")
	ErrInvalid     = errors.New("inbox: invalid")
	ErrFull        = errors.New("inbox: too many open requests")
	ErrUnavailable = errors.New("inbox: device actions are not connected")
	ErrGone        = errors.New("inbox: the notification is no longer on the device")
	ErrNoAction    = errors.New("inbox: the notification no longer offers this action")
)

type Kind string

const (
	KindApproval     Kind = "approval"
	KindQuestion     Kind = "question"
	KindNotification Kind = "notification"
	KindMessage      Kind = "message"
	KindInfo         Kind = "info"
)

type Decision string

const (
	AllowOnce   Decision = "allow-once"
	AllowAlways Decision = "allow-always"
	Deny        Decision = "deny"
	Expired     Decision = "expired"
	Answered    Decision = "answered"
)

const (
	StatusOpen     = "open"
	StatusPending  = "pending"
	StatusAllowed  = "allowed"
	StatusDenied   = "denied"
	StatusAnswered = "answered"
	StatusExpired  = "expired"

	maxItems      = 5000
	maxPending    = 200
	maxTitle      = 200
	maxBody       = 4000
	maxDetails    = 8000
	questionText  = "text"
	maxOptions    = 8
	maxActions    = 4
	maxThread     = 50
	maxThreadText = 2000
	maxAnswer     = 2000
	maxRef        = 200
	maxChatID     = 64
	maxSlug       = 64
	maxChatItems  = 20
	defaultTTL    = 10 * time.Minute
	maxTTL        = 24 * time.Hour
	seenTTL       = 7 * 24 * time.Hour
	seenRefresh   = 24 * time.Hour
	maxResync     = 500
	maxRecent     = 50
)

type InboxMessage struct {
	Out    bool   `json:"out"`
	Sender string `json:"sender"`
	Text   string `json:"text"`
}

type InboxItem struct {
	ID        string         `json:"id"`
	Kind      Kind           `json:"kind" enum:"approval,question,notification,message,info"`
	Source    string         `json:"source" enum:"app,agent,system"`
	Sender    string         `json:"sender"`
	SenderKey string         `json:"senderKey"`
	Task      string         `json:"task,omitempty"`
	Device    string         `json:"device,omitempty"`
	DeviceID  string         `json:"deviceId,omitempty"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	Details   string         `json:"details,omitempty"`
	Options   []string       `json:"options"`
	AllowText bool           `json:"allowText"`
	CanAlways bool           `json:"canAlways"`
	Actions   []string       `json:"actions"`
	Thread    []InboxMessage `json:"thread"`
	Color     string         `json:"color,omitempty"`
	Reply     bool           `json:"reply"`
	Status    string         `json:"status" enum:"open,pending,allowed,denied,answered,expired"`
	Answer    string         `json:"answer,omitempty"`
	Nonce     string         `json:"nonce,omitempty"`
	CreatedAt int64          `json:"createdAt"`
	ExpiresAt int64          `json:"expiresAt,omitempty"`
	Unread    bool           `json:"unread"`
	NeedsYou  bool           `json:"needsYou"`
	Chat      string         `json:"chat,omitempty" doc:"Agent chat the request was made in"`
	Skill     string         `json:"skill,omitempty" doc:"Skill a change card is about"`
	TaskID    string         `json:"taskId,omitempty" doc:"Scheduled task a notice is about"`
	Stale     bool           `json:"stale,omitempty" doc:"The notification is no longer on the device; its actions and reply are gone"`
	Asleep    bool           `json:"deviceAsleep,omitempty" doc:"The notification's device is stopped; a reply or action starts it first"`
}

type Resolution struct {
	ItemID   string
	Ref      string
	Kind     Kind
	Decision Decision
	Answer   string
}

type Callback interface {
	Resolved(ctx context.Context, r Resolution) error
}

type CallbackFunc func(ctx context.Context, r Resolution) error

func (f CallbackFunc) Resolved(ctx context.Context, r Resolution) error { return f(ctx, r) }

// Devices runs notification actions on devices. ref is the item's NotificationRef of the
// device's key. Reply, Act and Open start a stopped device first; they answer ErrGone when
// the notification is no longer on it and ErrNoAction when it no longer offers the action.
type Devices interface {
	Reply(ctx context.Context, deviceID, ref, text string) error
	Act(ctx context.Context, deviceID, ref, action string) error
	Open(ctx context.Context, deviceID, ref, pkg string) error
	Asleep(ctx context.Context, deviceID string) bool
}

type ApprovalRequest struct {
	Asker     string
	Ref       string
	Sender    string
	SenderKey string
	Task      string
	Device    string
	DeviceID  string
	Title     string
	Body      string
	Details   string
	GrantKey  string
	TTL       time.Duration
	// Chat is the agent chat that asks; empty takes it from the context (chatref).
	Chat string
}

type Ticket struct {
	ID       string
	Decision Decision
}

type QuestionRequest struct {
	Asker     string
	Ref       string
	Sender    string
	SenderKey string
	Task      string
	Device    string
	Title     string
	Body      string
	Details   string
	Options   []string
	AllowText bool
	TTL       time.Duration
	// Chat is the agent chat that asks; empty takes it from the context (chatref).
	Chat  string
	Skill string
}

type Notification struct {
	DeviceID string
	Device   string
	App      string
	AppLabel string
	Key      string
	Title    string
	Body     string
	Color    string
	Actions  []string
	Reply    bool
	Thread   []InboxMessage
}

type Message struct {
	Kind      Kind
	Source    string
	Sender    string
	SenderKey string
	Task      string
	Device    string
	Title     string
	Body      string
	// Chat is the agent chat the message is about; empty takes it from the context (chatref).
	Chat string
	// TaskID is the scheduled task the message is about.
	TaskID string
}

type InboxCounts struct {
	Unread int `json:"unread"`
	Needs  int `json:"needs"`
}

type Filter string

const (
	FilterAll   Filter = "all"
	FilterNeeds Filter = "needs"
	FilterApp   Filter = "app"
	FilterAgent Filter = "agent"
)

type InboxMute struct {
	SenderKey string `json:"senderKey"`
	Sender    string `json:"sender"`
	CreatedAt int64  `json:"createdAt"`
}

type InboxGrant struct {
	Key       string `json:"key"`
	Sender    string `json:"sender"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"createdAt"`
}

type Service struct {
	q   *db.Queries
	now func() time.Time
	log *slog.Logger

	mu        sync.RWMutex
	callbacks map[string]Callback
	devices   Devices
}

func New(q *db.Queries, now func() time.Time, log *slog.Logger) *Service {
	return &Service{q: q, now: now, log: log, callbacks: map[string]Callback{}}
}

func (s *Service) OnResolved(asker string, cb Callback) {
	s.mu.Lock()
	s.callbacks[asker] = cb
	s.mu.Unlock()
}

func (s *Service) SetDevices(d Devices) {
	s.mu.Lock()
	s.devices = d
	s.mu.Unlock()
}

func (s *Service) devicesOrNil() Devices {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.devices
}

func nonce() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func ttl(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultTTL
	}
	return min(d, maxTTL)
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (s *Service) insert(ctx context.Context, it db.InboxInsertParams) error {
	if err := s.q.InboxInsert(ctx, it); err != nil {
		return err
	}
	n, err := s.q.InboxCount(ctx)
	if err == nil && n > maxItems {
		_ = s.q.InboxPrune(ctx, n-maxItems)
	}
	return nil
}

func (s *Service) pendingFull(ctx context.Context) bool {
	open, err := s.q.InboxOpen(ctx, maxPending*4)
	if err != nil {
		return false
	}
	n := 0
	for _, it := range open {
		if it.Status == StatusPending {
			n++
		}
	}
	return n >= maxPending
}

func chatOf(ctx context.Context, given string) string {
	if given == "" {
		given = chatref.Chat(ctx)
	}
	if len(given) > maxChatID {
		return ""
	}
	return textcap.Line(given, maxChatID)
}

func (s *Service) RequestApproval(ctx context.Context, r ApprovalRequest) (Ticket, error) {
	title := textcap.Line(r.Title, maxTitle)
	if title == "" || r.Asker == "" || len(r.Ref) > maxRef {
		return Ticket{}, ErrInvalid
	}
	grant := textcap.Line(r.GrantKey, maxRef)
	if grant != "" {
		if n, err := s.q.InboxHasGrant(ctx, grant); err == nil && n > 0 {
			return Ticket{Decision: AllowAlways}, nil
		}
	}
	if s.pendingFull(ctx) {
		return Ticket{}, ErrFull
	}
	now := s.now()
	id := ids.New("inb_")
	sender := textcap.Line(r.Sender, maxTitle)
	err := s.insert(ctx, db.InboxInsertParams{
		ID: id, Kind: string(KindApproval), Source: "agent", Sender: sender, SenderKey: senderKey(r.SenderKey, "agent", sender),
		Task: textcap.Line(r.Task, maxTitle), Device: textcap.Line(r.Device, maxTitle), DeviceID: textcap.Line(r.DeviceID, maxRef),
		Ref: r.Ref, Asker: r.Asker, GrantKey: grant, Nonce: nonce(), Title: title, Body: textcap.Clean(r.Body, maxBody),
		Details: textcap.Clean(r.Details, maxDetails), Options: "[]", Actions: "[]", Thread: "[]", Status: StatusPending,
		CreatedAt: now.Unix(), ExpiresAt: now.Add(ttl(r.TTL)).Unix(), Chat: chatOf(ctx, r.Chat),
	})
	if err != nil {
		return Ticket{}, err
	}
	return Ticket{ID: id}, nil
}

func (s *Service) Ask(ctx context.Context, r QuestionRequest) (string, error) {
	title := textcap.Line(r.Title, maxTitle)
	opts := textcap.List(r.Options, maxOptions, maxTitle)
	if title == "" || r.Asker == "" || len(r.Ref) > maxRef || (len(opts) == 0 && !r.AllowText) {
		return "", ErrInvalid
	}
	if s.pendingFull(ctx) {
		return "", ErrFull
	}
	now := s.now()
	id := ids.New("inb_")
	sender := textcap.Line(r.Sender, maxTitle)
	details := textcap.Clean(r.Details, maxDetails)
	if details == questionText {
		details = ""
	}
	if r.AllowText {
		details = questionText
	}
	err := s.insert(ctx, db.InboxInsertParams{
		ID: id, Kind: string(KindQuestion), Source: "agent", Sender: sender, SenderKey: senderKey(r.SenderKey, "agent", sender),
		Task: textcap.Line(r.Task, maxTitle), Device: textcap.Line(r.Device, maxTitle), Ref: r.Ref, Asker: r.Asker, Nonce: nonce(),
		Title: title, Body: textcap.Clean(r.Body, maxBody), Details: details, Options: jsonOf(opts), Actions: "[]", Thread: "[]",
		Status: StatusPending, CreatedAt: now.Unix(), ExpiresAt: now.Add(ttl(r.TTL)).Unix(), Chat: chatOf(ctx, r.Chat),
		Skill: textcap.Line(r.Skill, maxSlug),
	})
	return id, err
}

func senderKey(given, source, sender string) string {
	if k := textcap.Line(given, maxRef); k != "" {
		return k
	}
	return source + ":" + sender
}

func (s *Service) Notify(ctx context.Context, n Notification) (string, error) {
	label := textcap.Line(n.AppLabel, maxTitle)
	if label == "" {
		label = textcap.Line(n.App, maxTitle)
	}
	title := textcap.Line(n.Title, maxTitle)
	if title == "" {
		title = label
	}
	if title == "" {
		return "", ErrInvalid
	}
	if !s.DeviceForwarding(ctx, n.DeviceID) {
		return "", nil
	}
	key := senderKey("", "app", textcap.Line(n.App, maxRef))
	if muted, err := s.q.InboxMuted(ctx, key); err == nil && muted > 0 {
		return "", nil
	}
	thread := cleanThread(n.Thread)
	body := textcap.Clean(n.Body, maxBody)
	actions := jsonOf(textcap.List(n.Actions, maxActions, 60))
	reply := int64(0)
	if n.Reply {
		reply = 1
	}
	device, deviceID, ref := textcap.Line(n.Device, maxTitle), textcap.Line(n.DeviceID, maxRef), NotificationRef(n.Key)
	color := textcap.Line(n.Color, 20)
	if ref != "" {
		prev, err := s.q.InboxOpenNotification(ctx, db.InboxOpenNotificationParams{DeviceID: deviceID, Ref: ref})
		if err == nil {
			old := []InboxMessage{}
			_ = json.Unmarshal([]byte(prev.Thread), &old)
			merged := mergeThread(old, thread, title, body, n.Reply)
			reopen := int64(0)
			if gainedIncoming(old, merged) || (len(merged) == 0 && (prev.Title != title || prev.Body != body)) {
				reopen = 1
			}
			return prev.ID, s.q.InboxUpdateNotification(ctx, db.InboxUpdateNotificationParams{
				Title: title, Body: body, Actions: actions, Thread: jsonOf(merged), Color: color, Reply: reply, Device: device,
				Reopen: reopen, Now: s.now().Unix(), ID: prev.ID,
			})
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		done, err := s.q.InboxDoneNotificationSame(ctx, db.InboxDoneNotificationSameParams{DeviceID: deviceID, Ref: ref, Title: title, Body: body})
		if err == nil {
			return done, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if n.Reply && len(thread) == 0 && body != "" {
		thread = []InboxMessage{{Sender: title, Text: textcap.Clean(body, maxThreadText)}}
	}
	id := ids.New("inb_")
	err := s.insert(ctx, db.InboxInsertParams{
		ID: id, Kind: string(KindNotification), Source: "app", Sender: label, SenderKey: key,
		Device: device, DeviceID: deviceID, Ref: ref, Title: title, Body: body, Options: "[]", Actions: actions,
		Thread: jsonOf(thread), Color: color, Reply: reply, Status: StatusOpen, CreatedAt: s.now().Unix(),
	})
	return id, err
}

func cleanThread(in []InboxMessage) []InboxMessage {
	if len(in) > maxThread {
		in = in[len(in)-maxThread:]
	}
	out := make([]InboxMessage, 0, len(in))
	for _, m := range in {
		text := textcap.Clean(m.Text, maxThreadText)
		if text == "" {
			continue
		}
		out = append(out, InboxMessage{Out: m.Out, Sender: textcap.Line(m.Sender, maxTitle), Text: text})
	}
	return out
}

func gainedIncoming(old, merged []InboxMessage) bool {
	if len(merged) == 0 {
		return false
	}
	last := merged[len(merged)-1]
	return !last.Out && (len(old) == 0 || old[len(old)-1] != last)
}

func mergeThread(old, fresh []InboxMessage, title, body string, reply bool) []InboxMessage {
	if len(fresh) > 0 {
		return fresh
	}
	text := textcap.Clean(body, maxThreadText)
	if !reply || text == "" {
		return old
	}
	if len(old) > 0 {
		last := old[len(old)-1]
		if !last.Out && last.Text == text {
			return old
		}
	}
	out := append(slices.Clone(old), InboxMessage{Sender: title, Text: text})
	if len(out) > maxThread {
		out = out[len(out)-maxThread:]
	}
	return out
}

func (s *Service) Post(ctx context.Context, m Message) (string, error) {
	title := textcap.Line(m.Title, maxTitle)
	if title == "" || (m.Kind != KindMessage && m.Kind != KindInfo) {
		return "", ErrInvalid
	}
	src := m.Source
	if src != "app" && src != "agent" {
		src = "system"
	}
	sender := textcap.Line(m.Sender, maxTitle)
	key := senderKey(m.SenderKey, src, sender)
	if muted, err := s.q.InboxMuted(ctx, key); err == nil && muted > 0 {
		return "", nil
	}
	id := ids.New("inb_")
	err := s.insert(ctx, db.InboxInsertParams{
		ID: id, Kind: string(m.Kind), Source: src, Sender: sender, SenderKey: key, Task: textcap.Line(m.Task, maxTitle),
		Device: textcap.Line(m.Device, maxTitle), Title: title, Body: textcap.Clean(m.Body, maxBody), Options: "[]", Actions: "[]",
		Thread: "[]", Status: StatusOpen, CreatedAt: s.now().Unix(), Chat: chatOf(ctx, m.Chat), TaskID: textcap.Line(m.TaskID, maxChatID),
	})
	return id, err
}

func toItem(r db.InboxItem) InboxItem {
	it := InboxItem{
		ID: r.ID, Kind: Kind(r.Kind), Source: r.Source, Sender: r.Sender, SenderKey: r.SenderKey, Task: r.Task, Device: r.Device,
		DeviceID: r.DeviceID, Title: r.Title, Body: r.Body, Color: r.Color, Reply: r.Reply == 1, Status: r.Status,
		Answer: r.Answer, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, Unread: r.ReadAt == 0, Chat: r.Chat, Skill: r.Skill, TaskID: r.TaskID,
		Options: []string{}, Actions: []string{}, Thread: []InboxMessage{}, Stale: r.StaleAt != 0,
	}
	if it.Kind == KindQuestion && r.Details == questionText {
		it.AllowText = true
	} else {
		it.Details = r.Details
	}
	_ = json.Unmarshal([]byte(r.Options), &it.Options)
	_ = json.Unmarshal([]byte(r.Actions), &it.Actions)
	_ = json.Unmarshal([]byte(r.Thread), &it.Thread)
	it.CanAlways = r.GrantKey != ""
	if r.Status == StatusPending {
		it.Nonce = r.Nonce
		it.NeedsYou = true
	}
	if it.Reply && r.AnsweredAt == 0 {
		it.NeedsYou = true
	}
	return it
}

func (s *Service) List(ctx context.Context, f Filter, cursor string, limit int) ([]InboxItem, string, error) {
	c, ok := page.Parse(cursor)
	if !ok {
		return nil, "", ErrInvalid
	}
	p := db.InboxListParams{BeforeAt: c.At, BeforeID: c.ID, Lim: int64(page.Limit(limit)) + 1}
	switch f {
	case FilterNeeds:
		p.Needs = 1
	case FilterApp, FilterAgent:
		p.Source = string(f)
	case FilterAll, "":
	default:
		return nil, "", ErrInvalid
	}
	if c.ID == "" {
		p.BeforeID = "\U0010FFFF"
	}
	rows, err := s.q.InboxList(ctx, p)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > page.Limit(limit) {
		rows = rows[:page.Limit(limit)]
		last := rows[len(rows)-1]
		next = page.Cursor{At: last.CreatedAt, ID: last.ID}.String()
	}
	out := make([]InboxItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, toItem(r))
	}
	s.asleep(ctx, out)
	return out, next, nil
}

func (s *Service) asleep(ctx context.Context, items []InboxItem) {
	d := s.devicesOrNil()
	if d == nil {
		return
	}
	known := map[string]bool{}
	for i, it := range items {
		if it.Kind != KindNotification || it.DeviceID == "" || it.Stale {
			continue
		}
		v, ok := known[it.DeviceID]
		if !ok {
			v = d.Asleep(ctx, it.DeviceID)
			known[it.DeviceID] = v
		}
		items[i].Asleep = v
	}
}

func (s *Service) Get(ctx context.Context, id string) (InboxItem, error) {
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return InboxItem{}, ErrNotFound
	}
	if err != nil {
		return InboxItem{}, err
	}
	out := []InboxItem{toItem(r)}
	s.asleep(ctx, out)
	return out[0], nil
}

// PendingForChat lists the approvals and questions of one agent chat that wait for the owner, oldest first.
func (s *Service) PendingForChat(ctx context.Context, chat string) ([]InboxItem, error) {
	out := []InboxItem{}
	if chat == "" || len(chat) > maxChatID {
		return out, nil
	}
	rows, err := s.q.InboxPendingForChat(ctx, db.InboxPendingForChatParams{Chat: chat, Limit: maxChatItems})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, toItem(r))
	}
	return out, nil
}

// SetChat links an item to the chat that started after it, such as a repair the owner agreed to; an item keeps its first chat.
func (s *Service) SetChat(ctx context.Context, id, chat string) error {
	if chat == "" || len(chat) > maxChatID {
		return ErrInvalid
	}
	n, err := s.q.InboxSetChat(ctx, db.InboxSetChatParams{Chat: chat, ID: id})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}

// Question is the status and answer of a question, for the asker that put it with ref.
func (s *Service) Question(ctx context.Context, id, asker, ref string) (status, answer string, err error) {
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (r.Kind != string(KindQuestion) || r.Asker != asker || r.Ref != ref) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	return r.Status, r.Answer, nil
}

func (s *Service) Counts(ctx context.Context) InboxCounts {
	c, err := s.q.InboxCounts(ctx)
	if err != nil {
		return InboxCounts{}
	}
	return InboxCounts{Unread: int(c.Unread), Needs: int(c.Needs)}
}

func (s *Service) MarkRead(ctx context.Context, id string) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return s.q.InboxMarkRead(ctx, db.InboxMarkReadParams{ReadAt: s.now().Unix(), ID: id})
}

func (s *Service) MarkAllRead(ctx context.Context) error {
	return s.q.InboxMarkAllRead(ctx, s.now().Unix())
}

func (s *Service) MarkDone(ctx context.Context, id string) error {
	it, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if it.Status == StatusPending {
		return ErrNotPending
	}
	now := s.now().Unix()
	_, err = s.q.InboxMarkDone(ctx, db.InboxMarkDoneParams{DoneAt: now, ReadAt: now, ID: id})
	return err
}

func (s *Service) Decide(ctx context.Context, id, nonce string, d Decision) error {
	if d != AllowOnce && d != AllowAlways && d != Deny {
		return ErrInvalid
	}
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if r.Kind != string(KindApproval) {
		return ErrInvalid
	}
	if d == AllowAlways && r.GrantKey == "" {
		return ErrInvalid
	}
	status := StatusAllowed
	if d == Deny {
		status = StatusDenied
	}
	n, err := s.q.InboxAnswer(ctx, db.InboxAnswerParams{Status: status, Answer: string(d), Now: s.now().Unix(), ID: id, Nonce: nonce})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotPending
	}
	if d == AllowAlways {
		_ = s.q.InboxGrant(ctx, db.InboxGrantParams{GrantKey: r.GrantKey, Sender: r.Sender, Title: r.Title, CreatedAt: s.now().Unix()})
	}
	s.resolve(ctx, r, Resolution{ItemID: id, Ref: r.Ref, Kind: KindApproval, Decision: d})
	return nil
}

func (s *Service) Answer(ctx context.Context, id, nonce, answer string) error {
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if r.Kind != string(KindQuestion) {
		return ErrInvalid
	}
	it := toItem(r)
	answer = textcap.Clean(answer, maxAnswer)
	if answer == "" || (!it.AllowText && !slices.Contains(it.Options, answer)) {
		return ErrInvalid
	}
	n, err := s.q.InboxAnswer(ctx, db.InboxAnswerParams{Status: StatusAnswered, Answer: answer, Now: s.now().Unix(), ID: id, Nonce: nonce})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotPending
	}
	s.resolve(ctx, r, Resolution{ItemID: id, Ref: r.Ref, Kind: KindQuestion, Decision: Answered, Answer: answer})
	return nil
}

func (s *Service) resolve(ctx context.Context, r db.InboxItem, res Resolution) {
	s.mu.RLock()
	cb := s.callbacks[r.Asker]
	s.mu.RUnlock()
	if cb == nil {
		return
	}
	if err := cb.Resolved(ctx, res); err != nil {
		s.log.Warn("inbox callback failed", "item", r.ID, "asker", r.Asker)
	}
}

// Withdraw expires a pending approval or question whose asker stopped waiting, so it no longer asks the owner.
func (s *Service) Withdraw(ctx context.Context, id string) error {
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	n, err := s.q.InboxExpire(ctx, db.InboxExpireParams{AnsweredAt: s.now().Unix(), ID: id})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotPending
	}
	s.resolve(ctx, r, Resolution{ItemID: id, Ref: r.Ref, Kind: Kind(r.Kind), Decision: Expired})
	return nil
}

func (s *Service) Reply(ctx context.Context, id, text string) error {
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	text = textcap.Clean(text, maxThreadText)
	if r.Kind != string(KindNotification) || r.Reply != 1 || text == "" {
		return ErrInvalid
	}
	if r.StaleAt != 0 {
		return ErrGone
	}
	d := s.devicesOrNil()
	if d == nil {
		return ErrUnavailable
	}
	if err := s.deviceErr(ctx, r.ID, d.Reply(ctx, r.DeviceID, r.Ref, text)); err != nil {
		return err
	}
	thread := []InboxMessage{}
	_ = json.Unmarshal([]byte(r.Thread), &thread)
	thread = append(thread, InboxMessage{Out: true, Sender: "", Text: text})
	if len(thread) > maxThread {
		thread = thread[len(thread)-maxThread:]
	}
	return s.q.InboxAppendThread(ctx, db.InboxAppendThreadParams{Thread: jsonOf(thread), Answer: text, AnsweredAt: s.now().Unix(), ID: id})
}

func (s *Service) Act(ctx context.Context, id, action string) error {
	it, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if it.Kind != KindNotification || !slices.Contains(it.Actions, action) {
		return ErrInvalid
	}
	d := s.devicesOrNil()
	if d == nil {
		return ErrUnavailable
	}
	r, err := s.q.InboxGet(ctx, id)
	if err != nil {
		return err
	}
	if r.StaleAt != 0 {
		return ErrGone
	}
	if err := s.deviceErr(ctx, id, d.Act(ctx, r.DeviceID, r.Ref, action)); err != nil {
		return err
	}
	return s.q.InboxMarkRead(ctx, db.InboxMarkReadParams{ReadAt: s.now().Unix(), ID: id})
}

// Open opens a notification on its device, starting the device first; a notification that is
// gone opens its app instead.
func (s *Service) Open(ctx context.Context, id string) error {
	r, err := s.q.InboxGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	pkg, ok := strings.CutPrefix(r.SenderKey, "app:")
	if r.Kind != string(KindNotification) || r.DeviceID == "" || !ok || pkg == "" {
		return ErrInvalid
	}
	d := s.devicesOrNil()
	if d == nil {
		return ErrUnavailable
	}
	key := r.Ref
	if r.StaleAt != 0 {
		key = ""
	}
	if err := d.Open(ctx, r.DeviceID, key, pkg); err != nil {
		return ErrUnavailable
	}
	return s.q.InboxMarkRead(ctx, db.InboxMarkReadParams{ReadAt: s.now().Unix(), ID: id})
}

func (s *Service) deviceErr(ctx context.Context, id string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrGone):
		_ = s.q.InboxSetStale(ctx, db.InboxSetStaleParams{StaleAt: s.now().Unix(), ID: id})
		return ErrGone
	case errors.Is(err, ErrNoAction):
		return ErrNoAction
	}
	return ErrUnavailable
}

// NotificationRef is how the Inbox keeps a device's notification key: the key itself when it
// is short single-line text, a hash of it otherwise, so every match against the device's key
// goes through the same form.
func NotificationRef(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= maxRef && textcap.Line(key, maxRef) == key {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Seen reports whether a device already showed this notification with the same content
// (hash). Records live 7 days past the last time they were seen; MarkSeen writes one.
func (s *Service) Seen(ctx context.Context, deviceID, key string, hash []byte) bool {
	now := s.now()
	r, err := s.q.NotificationSeen(ctx, db.NotificationSeenParams{DeviceID: deviceID, Key: key})
	if err != nil || !bytes.Equal(r.Hash, hash) {
		return false
	}
	if now.Sub(time.Unix(r.SeenAt, 0)) >= seenRefresh {
		s.MarkSeen(ctx, deviceID, key, hash)
	}
	return true
}

// MarkSeen records a notification's content once it has been handled.
func (s *Service) MarkSeen(ctx context.Context, deviceID, key string, hash []byte) {
	_ = s.q.NotificationSeenPut(ctx, db.NotificationSeenPutParams{DeviceID: deviceID, Key: key, Hash: hash, SeenAt: s.now().Unix()})
}

// Present clears the stale mark of a device's notification that showed again.
func (s *Service) Present(ctx context.Context, deviceID, key string) {
	_ = s.q.InboxNotificationPresent(ctx, db.InboxNotificationPresentParams{DeviceID: deviceID, Ref: NotificationRef(key)})
}

// Removed marks a device's notification as no longer on the device; the item stays.
func (s *Service) Removed(ctx context.Context, deviceID, key string) {
	if deviceID == "" || key == "" {
		return
	}
	_, _ = s.q.InboxNotificationGone(ctx, db.InboxNotificationGoneParams{Now: s.now().Unix(), DeviceID: deviceID, Ref: NotificationRef(key)})
}

// Resynced marks every open notification of a device that is not among keys, the device's
// full list, as no longer on the device.
func (s *Service) Resynced(ctx context.Context, deviceID string, keys []string) {
	if deviceID == "" || len(keys) >= maxResync {
		return
	}
	rows, err := s.q.InboxOpenNotificationRefs(ctx, db.InboxOpenNotificationRefsParams{DeviceID: deviceID, Limit: maxItems})
	if err != nil {
		return
	}
	on := make(map[string]bool, len(keys))
	for _, k := range keys {
		on[NotificationRef(k)] = true
	}
	now := s.now().Unix()
	for _, r := range rows {
		if !on[r.Ref] {
			_ = s.q.InboxSetStale(ctx, db.InboxSetStaleParams{StaleAt: now, ID: r.ID})
		}
	}
}

type RecentFilter struct {
	App      string
	DeviceID string
	Since    time.Time
	Limit    int
}

type RecentNotification struct {
	ID       string         `json:"id"`
	Device   string         `json:"device"`
	DeviceID string         `json:"deviceId"`
	App      string         `json:"app"`
	AppLabel string         `json:"appLabel"`
	Title    string         `json:"title"`
	Body     string         `json:"body,omitempty"`
	Thread   []InboxMessage `json:"thread,omitempty"`
	At       int64          `json:"at"`
	Stale    bool           `json:"stale,omitempty"`
	Withheld bool           `json:"withheld,omitempty"`
}

// RecentNotifications lists the newest app notifications in the Inbox, done ones included,
// for agents with inbox.read.
func (s *Service) RecentNotifications(ctx context.Context, f RecentFilter) ([]RecentNotification, error) {
	limit := f.Limit
	if limit <= 0 || limit > maxRecent {
		limit = maxRecent
	}
	key := ""
	if f.App != "" {
		key = AppSenderKey(f.App)
	}
	since := int64(0)
	if !f.Since.IsZero() {
		since = f.Since.Unix()
	}
	rows, err := s.q.InboxRecentNotifications(ctx, db.InboxRecentNotificationsParams{SenderKey: key, DeviceID: f.DeviceID, Since: since, Lim: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]RecentNotification, 0, len(rows))
	for _, r := range rows {
		it := toItem(r)
		pkg, _ := strings.CutPrefix(r.SenderKey, "app:")
		n := RecentNotification{ID: it.ID, Device: it.Device, DeviceID: it.DeviceID, App: pkg, AppLabel: it.Sender, Title: it.Title, Body: it.Body, At: it.CreatedAt, Stale: it.Stale}
		if len(it.Thread) > 0 {
			n.Thread = it.Thread
		}
		out = append(out, n)
	}
	return out, nil
}

func (s *Service) Mute(ctx context.Context, id string) error {
	it, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if it.Kind == KindApproval || it.Kind == KindQuestion {
		return ErrInvalid
	}
	now := s.now().Unix()
	if err := s.q.InboxMute(ctx, db.InboxMuteParams{SenderKey: it.SenderKey, Sender: it.Sender, CreatedAt: now}); err != nil {
		return err
	}
	return s.q.InboxDoneBySender(ctx, db.InboxDoneBySenderParams{DoneAt: now, SenderKey: it.SenderKey})
}

func AppSenderKey(pkg string) string { return senderKey("", "app", textcap.Line(pkg, maxRef)) }

func (s *Service) AppForwarding(ctx context.Context, pkg string) (bool, error) {
	n, err := s.q.InboxMuted(ctx, AppSenderKey(pkg))
	return n == 0, err
}

func (s *Service) SetAppForwarding(ctx context.Context, pkg, label string, on bool) error {
	if textcap.Line(pkg, maxRef) == "" {
		return ErrInvalid
	}
	key := AppSenderKey(pkg)
	if on {
		return s.q.InboxUnmute(ctx, key)
	}
	sender := textcap.Line(label, maxTitle)
	if sender == "" {
		sender = textcap.Line(pkg, maxTitle)
	}
	return s.q.InboxMuteSender(ctx, db.InboxMuteSenderParams{SenderKey: key, Sender: sender, CreatedAt: s.now().Unix()})
}

func (s *Service) DeviceForwarding(ctx context.Context, deviceID string) bool {
	if deviceID == "" {
		return true
	}
	n, err := s.q.InboxDeviceMuted(ctx, deviceID)
	return err == nil && n == 0
}

func (s *Service) SetDeviceForwarding(ctx context.Context, deviceID string, on bool) error {
	if deviceID == "" || len(deviceID) > maxRef {
		return ErrInvalid
	}
	if on {
		return s.q.InboxUnmuteDevice(ctx, deviceID)
	}
	return s.q.InboxMuteDevice(ctx, db.InboxMuteDeviceParams{DeviceID: deviceID, CreatedAt: s.now().Unix()})
}

func (s *Service) Unmute(ctx context.Context, key string) error { return s.q.InboxUnmute(ctx, key) }

func (s *Service) Mutes(ctx context.Context) ([]InboxMute, error) {
	rows, err := s.q.InboxMutes(ctx, page.MaxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]InboxMute, 0, len(rows))
	for _, r := range rows {
		out = append(out, InboxMute{SenderKey: r.SenderKey, Sender: r.Sender, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

func (s *Service) Grants(ctx context.Context) ([]InboxGrant, error) {
	rows, err := s.q.InboxGrants(ctx, page.MaxLimit)
	if err != nil {
		return nil, err
	}
	out := make([]InboxGrant, 0, len(rows))
	for _, r := range rows {
		out = append(out, InboxGrant{Key: r.GrantKey, Sender: r.Sender, Title: r.Title, CreatedAt: r.CreatedAt})
	}
	return out, nil
}

func (s *Service) RevokeGrant(ctx context.Context, key string) error {
	return s.q.InboxRevokeGrant(ctx, key)
}

func (s *Service) Sweep(ctx context.Context) int {
	_, _ = s.q.NotificationSeenPrune(ctx, s.now().Add(-seenTTL).Unix())
	now := s.now().Unix()
	rows, err := s.q.InboxExpired(ctx, db.InboxExpiredParams{ExpiresAt: now, Limit: 500})
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range rows {
		if c, err := s.q.InboxExpire(ctx, db.InboxExpireParams{AnsweredAt: now, ID: r.ID}); err != nil || c != 1 {
			continue
		}
		n++
		s.resolve(ctx, r, Resolution{ItemID: r.ID, Ref: r.Ref, Kind: Kind(r.Kind), Decision: Expired})
	}
	return n
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}

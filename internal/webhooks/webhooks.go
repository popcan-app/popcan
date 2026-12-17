package webhooks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound = errors.New("webhooks: not found")
	ErrInvalid  = errors.New("webhooks: invalid webhook")
	ErrLimit    = errors.New("webhooks: too many webhooks")
	ErrSecret   = errors.New("webhooks: the address cannot be read or stored")
	ErrStorage  = errors.New("webhooks: storage failed")
)

const (
	EventTaskFailed     = "task.failed"
	EventBackupFinished = "backup.finished"
	EventBackupFailed   = "backup.failed"
	// EventCallTranscribed says that the text of a call is ready to be read, not what it says.
	EventCallTranscribed = "call.transcribed"
	EventTest            = "test"

	MaxWebhooks = 16
	MaxPending  = 1000
	Window      = 7 * 24 * time.Hour

	statusPending = "pending"
	statusOK      = "ok"
	statusFailed  = "failed"

	batch  = 32
	reader = "Webhooks"
)

var Events = []string{EventTaskFailed, EventBackupFinished, EventBackupFailed, EventCallTranscribed}

var backoff = []time.Duration{30 * time.Second, 5 * time.Minute, time.Hour}

type Webhook struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Host     string   `json:"host" doc:"Host of the address; the address itself is never returned"`
	Events   []string `json:"events"`
	Enabled  bool     `json:"enabled"`
	Failures int64    `json:"failures" doc:"Deliveries given up in the last 7 days"`
	Pending  int64    `json:"pending"`
	LastOK   int64    `json:"lastOk,omitempty"`
}

type Input struct {
	Name    string
	URL     string
	Events  []string
	Enabled bool
}

type sealed struct {
	URL string `json:"url"`
	Key string `json:"key"`
}

type Payload struct {
	Version int               `json:"version"`
	ID      string            `json:"id"`
	Event   string            `json:"event"`
	At      int64             `json:"at"`
	Data    map[string]string `json:"data"`
}

type Sender interface {
	Send(ctx context.Context, d Delivery) error
}

type Delivery struct {
	URL  string
	Key  string
	ID   string
	Body []byte
	At   time.Time
}

type Service struct {
	q       *db.Queries
	secrets secrets.Store
	send    Sender
	now     func() time.Time
	mu      sync.Mutex
	kick    chan struct{}
}

func New(q *db.Queries, sec secrets.Store, send Sender, now func() time.Time) *Service {
	return &Service{q: q, secrets: sec, send: send, now: now, kick: make(chan struct{}, 1)}
}

func parseURL(s string) (string, error) {
	if s == "" || len(s) > 2048 || strings.ContainsFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f }) {
		return "", ErrInvalid
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return "", ErrInvalid
	}
	return textcap.Line(u.Host, 260), nil
}

func cleanEvents(in []string) ([]string, error) {
	out := []string{}
	for _, e := range Events {
		if slices.Contains(in, e) {
			out = append(out, e)
		}
	}
	for _, e := range in {
		if !slices.Contains(Events, e) {
			return nil, ErrInvalid
		}
	}
	if len(out) == 0 {
		return nil, ErrInvalid
	}
	return out, nil
}

func newKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return "whsec_" + base64.RawURLEncoding.EncodeToString(b)
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) put(ctx context.Context, name string, v sealed) (string, error) {
	b, _ := json.Marshal(v)
	id, err := s.secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "Webhook: " + name, Value: string(b), Private: true})
	if err != nil {
		return "", ErrSecret
	}
	return id, nil
}

func (s *Service) open(ctx context.Context, id string) (sealed, error) {
	var v sealed
	raw, err := s.secrets.Value(ctx, id, reader)
	if err != nil || json.Unmarshal([]byte(raw), &v) != nil || v.URL == "" || v.Key == "" {
		return sealed{}, ErrSecret
	}
	if _, err := parseURL(v.URL); err != nil {
		return sealed{}, ErrSecret
	}
	return v, nil
}

func fromRow(r db.Webhook) Webhook {
	w := Webhook{ID: r.ID, Name: r.Name, Host: r.Host, Enabled: r.Enabled == 1, Events: []string{}}
	_ = json.Unmarshal([]byte(r.Events), &w.Events)
	return w
}

func (s *Service) List(ctx context.Context) ([]Webhook, error) {
	rows, err := s.q.ListWebhooks(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	stats, err := s.q.WebhookStats(ctx, s.now().Add(-Window).Unix())
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]Webhook, 0, len(rows))
	for _, r := range rows {
		w := fromRow(r)
		for _, st := range stats {
			if st.WebhookID == r.ID {
				w.Failures, w.Pending, w.LastOK = st.Failed, st.Pending, st.LastOk
			}
		}
		out = append(out, w)
	}
	return out, nil
}

func (s *Service) row(ctx context.Context, id string) (db.Webhook, error) {
	r, err := s.q.GetWebhook(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, ErrStorage
	}
	return r, nil
}

func (s *Service) get(ctx context.Context, id string) (Webhook, error) {
	l, err := s.List(ctx)
	if err != nil {
		return Webhook{}, err
	}
	for _, w := range l {
		if w.ID == id {
			return w, nil
		}
	}
	return Webhook{}, ErrNotFound
}

func (s *Service) Create(ctx context.Context, in Input) (Webhook, string, error) {
	name := textcap.Line(in.Name, 60)
	host, err := parseURL(in.URL)
	if err != nil || name == "" {
		return Webhook{}, "", ErrInvalid
	}
	events, err := cleanEvents(in.Events)
	if err != nil {
		return Webhook{}, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, err := s.q.CountWebhooks(ctx); err != nil {
		return Webhook{}, "", ErrStorage
	} else if n >= MaxWebhooks {
		return Webhook{}, "", ErrLimit
	}
	key := newKey()
	secretID, err := s.put(ctx, name, sealed{URL: in.URL, Key: key})
	if err != nil {
		return Webhook{}, "", err
	}
	id := ids.New("hook_")
	ev, _ := json.Marshal(events)
	if err := s.q.InsertWebhook(ctx, db.InsertWebhookParams{ID: id, Name: name, Host: host, Events: string(ev), Enabled: flag(in.Enabled), SecretID: secretID, CreatedAt: s.now().Unix()}); err != nil {
		_ = s.secrets.Delete(context.WithoutCancel(ctx), secretID)
		return Webhook{}, "", ErrStorage
	}
	w, err := s.get(ctx, id)
	return w, key, err
}

func (s *Service) Update(ctx context.Context, id string, in Input) (Webhook, error) {
	name := textcap.Line(in.Name, 60)
	events, err := cleanEvents(in.Events)
	if err != nil || name == "" {
		return Webhook{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.row(ctx, id)
	if err != nil {
		return Webhook{}, err
	}
	host, secretID := r.Host, r.SecretID
	if in.URL != "" {
		if host, err = parseURL(in.URL); err != nil {
			return Webhook{}, err
		}
		v, err := s.open(ctx, r.SecretID)
		if err != nil {
			return Webhook{}, err
		}
		v.URL = in.URL
		if secretID, err = s.put(ctx, name, v); err != nil {
			return Webhook{}, err
		}
	}
	ev, _ := json.Marshal(events)
	if err := s.q.UpdateWebhook(ctx, db.UpdateWebhookParams{Name: name, Host: host, Events: string(ev), Enabled: flag(in.Enabled), SecretID: secretID, ID: id}); err != nil {
		if secretID != r.SecretID {
			_ = s.secrets.Delete(context.WithoutCancel(ctx), secretID)
		}
		return Webhook{}, ErrStorage
	}
	if secretID != r.SecretID {
		_ = s.secrets.Delete(context.WithoutCancel(ctx), r.SecretID)
	}
	return s.get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	if err := s.q.DeleteWebhookDeliveries(ctx, id); err != nil {
		return ErrStorage
	}
	if _, err := s.q.DeleteWebhook(ctx, id); err != nil {
		return ErrStorage
	}
	_ = s.secrets.Delete(context.WithoutCancel(ctx), r.SecretID)
	return nil
}

func (s *Service) payload(event string, data map[string]string) (string, []byte) {
	id := ids.New("evt_")
	clean := make(map[string]string, len(data))
	for k, v := range data {
		clean[k] = textcap.Line(v, 200)
	}
	b, _ := json.Marshal(Payload{Version: 1, ID: id, Event: event, At: s.now().Unix(), Data: clean})
	return id, b
}

func (s *Service) Test(ctx context.Context, id string) error {
	r, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	v, err := s.open(ctx, r.SecretID)
	if err != nil {
		return err
	}
	eid, body := s.payload(EventTest, nil)
	return s.send.Send(ctx, Delivery{URL: v.URL, Key: v.Key, ID: eid, Body: body, At: s.now()})
}

func (s *Service) Emit(ctx context.Context, event string, data map[string]string) error {
	if !slices.Contains(Events, event) {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.q.ListWebhooks(ctx)
	if err != nil {
		return ErrStorage
	}
	pending, err := s.q.CountPendingWebhookDeliveries(ctx)
	if err != nil {
		return ErrStorage
	}
	now := s.now().Unix()
	for _, r := range rows {
		if r.Enabled != 1 || !slices.Contains(fromRow(r).Events, event) {
			continue
		}
		if pending >= MaxPending {
			return ErrLimit
		}
		id, body := s.payload(event, data)
		if err := s.q.InsertWebhookDelivery(ctx, db.InsertWebhookDeliveryParams{ID: id, WebhookID: r.ID, Event: event, Body: string(body), NextAt: now, CreatedAt: now}); err != nil {
			return ErrStorage
		}
		pending++
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

func (s *Service) Tick(ctx context.Context) error {
	now := s.now()
	if err := s.q.PruneWebhookDeliveries(ctx, now.Add(-Window).Unix()); err != nil {
		return ErrStorage
	}
	due, err := s.q.DueWebhookDeliveries(ctx, db.DueWebhookDeliveriesParams{NextAt: now.Unix(), Limit: batch})
	if err != nil {
		return ErrStorage
	}
	var wg sync.WaitGroup
	byHook := map[string][]db.WebhookDelivery{}
	for _, d := range due {
		byHook[d.WebhookID] = append(byHook[d.WebhookID], d)
	}
	for id, list := range byHook {
		wg.Go(func() { s.deliver(ctx, id, list) })
	}
	wg.Wait()
	return ctx.Err()
}

func (s *Service) deliver(ctx context.Context, id string, list []db.WebhookDelivery) {
	r, err := s.row(ctx, id)
	if err != nil {
		return
	}
	v, openErr := s.open(ctx, r.SecretID)
	for _, d := range list {
		err := openErr
		if err == nil && r.Enabled != 1 {
			err = ErrDisabled
		}
		if err == nil {
			err = s.send.Send(ctx, Delivery{URL: v.URL, Key: v.Key, ID: d.ID, Body: []byte(d.Body), At: s.now()})
		}
		if ctx.Err() != nil {
			return
		}
		p := db.SetWebhookDeliveryParams{ID: d.ID, Status: statusOK, Attempts: d.Attempts + 1}
		if err != nil {
			p.Error = public(err).Error()
			if int(d.Attempts) < len(backoff) && !errors.Is(err, ErrDisabled) {
				p.Status, p.NextAt = statusPending, s.now().Add(backoff[d.Attempts]).Unix()
			} else {
				p.Status = statusFailed
			}
		}
		_ = s.q.SetWebhookDelivery(ctx, p)
	}
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		_ = s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}

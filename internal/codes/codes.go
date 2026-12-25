package codes

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	DefaultTTL     = 10 * time.Minute
	MaxList        = 50
	maxStored      = 2000
	SourceMail     = "mail"
	SourceSMS      = "sms"
	SourceNotified = "notification"
)

type Code struct {
	ID               string `json:"id"`
	Code             string `json:"code"`
	Source           string `json:"source" enum:"mail,sms,notification"`
	Ref              string `json:"ref"`
	Sender           string `json:"sender"`
	App              string `json:"app,omitempty"`
	Mailbox          string `json:"mailbox,omitempty"`
	At               int64  `json:"at"`
	ExpiresAt        int64  `json:"expiresAt"`
	RemainingSeconds int    `json:"remainingSeconds"`
	TotalSeconds     int    `json:"totalSeconds"`
}

type CodeList struct {
	Items []Code `json:"items"`
}

type Notification struct {
	App      string
	AppLabel string
	Key      string
	Title    string
	Body     string
}

type Access struct {
	Agent   bool
	Allowed bool
	// Mailboxes are those an agent may see; empty means none.
	Mailboxes     []string
	SMS           bool
	Notifications bool
	// Kept are the apps whose notifications an agent is not told of.
	Kept []string
}

type Options struct {
	Store  *store.Store
	TTL    time.Duration
	Now    func() time.Time
	Log    *slog.Logger
	Access func(ctx context.Context) Access
}

type Service struct {
	q      *db.Queries
	ttl    time.Duration
	now    func() time.Time
	log    *slog.Logger
	access func(ctx context.Context) Access
}

func New(o Options) *Service {
	if o.TTL <= 0 {
		o.TTL = DefaultTTL
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	if o.Access == nil {
		o.Access = func(context.Context) Access { return Access{Allowed: true} }
	}
	return &Service{q: o.Store.Q, ttl: o.TTL, now: o.Now, log: o.Log, access: o.Access}
}

func (s *Service) FromNotification(ctx context.Context, n Notification) bool {
	code := msgscan.Code(textcap.Clean(n.Title+"\n"+n.Body, 4000))
	if code == "" {
		return false
	}
	now := s.now()
	if c, _ := s.q.CodeCount(ctx); c >= maxStored {
		_ = s.q.CodePrune(ctx, now.Unix())
		if c, _ := s.q.CodeCount(ctx); c >= maxStored {
			return false
		}
	}
	label := textcap.Line(n.AppLabel, 100)
	if label == "" {
		label = textcap.Line(n.App, 100)
	}
	ref := textcap.Line(n.Key, 200) + ":" + code
	rows, err := s.q.CodeInsert(ctx, db.CodeInsertParams{
		ID: ids.New("code_"), Code: code, Source: SourceNotified, Ref: ref, Sender: label, App: textcap.Line(n.App, deviceapi.MaxAppTarget),
		DeviceID: "", Device: "", At: now.Unix(), ExpiresAt: now.Add(s.ttl).Unix(),
	})
	if err != nil || rows == 0 {
		return false
	}
	s.log.Info("code collected", "source", SourceNotified)
	return true
}

func (s *Service) finish(c Code, now int64) Code {
	c.TotalSeconds = int(s.ttl / time.Second)
	if c.ExpiresAt == 0 {
		c.ExpiresAt = c.At + int64(c.TotalSeconds)
	}
	c.RemainingSeconds = int(max(0, c.ExpiresAt-now))
	return c
}

func (s *Service) List(ctx context.Context, a Access) (CodeList, error) {
	now := s.now()
	since := now.Add(-s.ttl).Unix()
	out := CodeList{Items: []Code{}}
	mail, err := s.q.CodeMailRecent(ctx, db.CodeMailRecentParams{CreatedAt: since, Limit: MaxList})
	if err != nil {
		return out, err
	}
	for _, m := range mail {
		if a.Agent && !slices.Contains(a.Mailboxes, m.AccountID) {
			continue
		}
		sender := m.FromName
		if sender == "" {
			sender = m.FromAddr
		}
		out.Items = append(out.Items, s.finish(Code{ID: "mail:" + m.ID, Code: m.Code, Source: SourceMail, Ref: m.ID, Sender: sender, Mailbox: m.AccountID, At: m.CreatedAt}, now.Unix()))
	}
	var sms []db.CodeSMSRecentRow
	if !a.Agent || a.SMS {
		if sms, err = s.q.CodeSMSRecent(ctx, db.CodeSMSRecentParams{CreatedAt: since, Limit: MaxList}); err != nil {
			return out, err
		}
	}
	for _, m := range sms {
		out.Items = append(out.Items, s.finish(Code{ID: "sms:" + m.ID, Code: m.Code, Source: SourceSMS, Ref: m.ID, Sender: m.Peer, At: m.CreatedAt}, now.Unix()))
	}
	var stored []db.Code
	if !a.Agent || a.Notifications {
		if stored, err = s.q.CodeListStored(ctx, db.CodeListStoredParams{ExpiresAt: now.Unix(), Limit: MaxList}); err != nil {
			return out, err
		}
	}
	for _, c := range stored {
		if pkg, _, _ := strings.Cut(c.App, "@"); a.Agent && slices.Contains(a.Kept, pkg) {
			continue
		}
		out.Items = append(out.Items, s.finish(Code{ID: c.ID, Code: c.Code, Source: c.Source, Ref: c.Ref, Sender: c.Sender, App: c.App, At: c.At, ExpiresAt: c.ExpiresAt}, now.Unix()))
	}
	slices.SortStableFunc(out.Items, func(x, y Code) int {
		if x.At != y.At {
			return int(y.At - x.At)
		}
		return strings.Compare(x.ID, y.ID)
	})
	if len(out.Items) > MaxList {
		out.Items = out.Items[:MaxList]
	}
	return out, nil
}

func (s *Service) Sweep(ctx context.Context) {
	_ = s.q.CodePrune(ctx, s.now().Unix())
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func Register(srv *api.Server, s *Service) {
	api.Register(srv, api.Scoped(huma.Operation{
		OperationID: "codes-list", Method: http.MethodGet, Path: "/api/v1/codes", Tags: []string{"Codes"},
		Summary: "One-time codes from mail, SMS and device notifications that have not expired, newest first",
	}, "mail.read"), func(ctx context.Context, _ *struct{}) (*struct{ Body CodeList }, error) {
		a := s.access(ctx)
		p, ok := api.PrincipalFrom(ctx)
		a.SMS = !ok || p.Can("numbers.read")
		a.Notifications = !ok || p.Can("inbox.read")
		if a.Agent && !a.Allowed {
			return nil, huma.Error403Forbidden("the owner does not let agents use codes")
		}
		l, err := s.List(ctx, a)
		if err != nil {
			return nil, api.Err(err)
		}
		return &struct{ Body CodeList }{Body: l}, nil
	})
}

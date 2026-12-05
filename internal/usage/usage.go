package usage

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var ErrStorage = errors.New("usage: storage failure")

const (
	KindModel  = "model"
	KindTask   = "task"
	KindChat   = "chat"
	KindSkill  = "skill"
	KindClient = "client"
	KindDevice = "device"

	MaxRowsPerDay = 2000
	KeepDays      = 400
	MaxDays       = 90
	Other         = "other"
)

type Tokens struct {
	Provider string
	Model    string
	Source   string
	SourceID string
	Label    string
	Input    int64
	Output   int64
	Cached   int64
}

type Service struct {
	q   *db.Queries
	now func() time.Time
	loc *time.Location
}

func New(q *db.Queries, now func() time.Time, loc *time.Location) *Service {
	if loc == nil {
		loc = time.UTC
	}
	return &Service{q: q, now: now, loc: loc}
}

func (s *Service) day(t time.Time) string { return t.In(s.loc).Format(time.DateOnly) }

func (s *Service) add(ctx context.Context, p db.AddUsageParams) error {
	p.Day = s.day(s.now())
	p.Subject = textcap.Line(p.Subject, 80)
	p.Model = textcap.Line(p.Model, 80)
	p.Label = textcap.Line(p.Label, 80)
	if p.Subject == "" {
		p.Subject = Other
	}
	n, err := s.q.CountUsageRows(ctx, p.Day)
	if err != nil {
		return ErrStorage
	}
	if n >= MaxRowsPerDay {
		exists, err := s.q.UsageRowExists(ctx, db.UsageRowExistsParams{Day: p.Day, Kind: p.Kind, Subject: p.Subject, Model: p.Model})
		if err != nil {
			return ErrStorage
		}
		if exists == 0 {
			p.Subject, p.Model, p.Label = Other, "", ""
		}
	}
	if err := s.q.AddUsage(ctx, p); err != nil {
		return ErrStorage
	}
	return nil
}

func nonNeg(v int64) int64 { return max(v, 0) }

func (s *Service) RecordTokens(ctx context.Context, t Tokens) error {
	in, out, cached := nonNeg(t.Input), nonNeg(t.Output), nonNeg(t.Cached)
	if err := s.add(ctx, db.AddUsageParams{Kind: KindModel, Subject: t.Provider, Model: t.Model, Requests: 1, Input: in, Output: out, Cached: cached}); err != nil {
		return err
	}
	switch t.Source {
	case KindTask, KindChat, KindClient:
		return s.add(ctx, db.AddUsageParams{Kind: t.Source, Subject: t.SourceID, Model: t.Model, Label: t.Label, Requests: 1, Input: in, Output: out, Cached: cached})
	}
	return nil
}

func (s *Service) RecordRun(ctx context.Context, skill string, failed bool, seconds int64) error {
	f := int64(0)
	if failed {
		f = 1
	}
	return s.add(ctx, db.AddUsageParams{Kind: KindSkill, Subject: skill, Requests: 1, Failed: f, Seconds: nonNeg(seconds)})
}

func (s *Service) RecordClient(ctx context.Context, id, label string) error {
	return s.add(ctx, db.AddUsageParams{Kind: KindClient, Subject: id, Label: label, Requests: 1})
}

func (s *Service) RecordDevice(ctx context.Context, id string, seconds int64) error {
	return s.add(ctx, db.AddUsageParams{Kind: KindDevice, Subject: id, Seconds: nonNeg(seconds)})
}

func (s *Service) TokensToday(ctx context.Context) (int64, error) {
	n, err := s.q.TokensOnDay(ctx, s.day(s.now()))
	if err != nil {
		return 0, ErrStorage
	}
	return n, nil
}

func (s *Service) Prune(ctx context.Context) error {
	if err := s.q.PruneUsage(ctx, s.day(s.now().AddDate(0, 0, -KeepDays))); err != nil {
		return ErrStorage
	}
	return nil
}

type UsageRow struct {
	Kind     string `json:"kind" enum:"model,task,chat,skill,client,device"`
	Subject  string `json:"subject"`
	Model    string `json:"model,omitempty"`
	Label    string `json:"label,omitempty"`
	Requests int64  `json:"requests"`
	Failed   int64  `json:"failed"`
	Input    int64  `json:"input"`
	Output   int64  `json:"output"`
	Cached   int64  `json:"cached"`
	Seconds  int64  `json:"seconds"`
}

type UsageDay struct {
	Day      string `json:"day"`
	Model    string `json:"model"`
	Requests int64  `json:"requests"`
	Input    int64  `json:"input"`
	Output   int64  `json:"output"`
	Cached   int64  `json:"cached"`
}

type UsageReport struct {
	From        string     `json:"from"`
	Today       string     `json:"today"`
	Rows        []UsageRow `json:"rows"`
	Daily       []UsageDay `json:"daily"`
	TokensToday int64      `json:"tokensToday"`
	DailyBudget int64      `json:"dailyBudget"`
}

func (s *Service) Report(ctx context.Context, days int, budget int64) (UsageReport, error) {
	days = min(max(days, 1), MaxDays)
	now := s.now()
	from := s.day(now.AddDate(0, 0, -(days - 1)))
	sums, err := s.q.SumUsage(ctx, from)
	if err != nil {
		return UsageReport{}, ErrStorage
	}
	daily, err := s.q.DailyUsage(ctx, from)
	if err != nil {
		return UsageReport{}, ErrStorage
	}
	today, err := s.TokensToday(ctx)
	if err != nil {
		return UsageReport{}, err
	}
	r := UsageReport{From: from, Today: s.day(now), Rows: make([]UsageRow, 0, len(sums)), Daily: make([]UsageDay, 0, len(daily)), TokensToday: today, DailyBudget: budget}
	for _, v := range sums {
		r.Rows = append(r.Rows, UsageRow{Kind: v.Kind, Subject: v.Subject, Model: v.Model, Label: v.Label, Requests: v.Requests, Failed: v.Failed, Input: v.Input, Output: v.Output, Cached: v.Cached, Seconds: v.Seconds})
	}
	for _, v := range daily {
		r.Daily = append(r.Daily, UsageDay{Day: v.Day, Model: v.Model, Requests: v.Requests, Input: v.Input, Output: v.Output, Cached: v.Cached})
	}
	return r, nil
}

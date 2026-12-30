package usage

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/contracts/bundle"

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
	Written  int64
	TTL      string
	// Plan marks tokens an external agent used within the owner's plan: they count and cost nothing, but are worth something.
	// They may be the sum of several requests.
	Plan bool
	// Correction adds tokens to a call already recorded.
	Correction bool
}

type Config struct {
	Prices        func(ctx context.Context) string
	MonthlyBudget func(ctx context.Context) int64
	// Counted hears of the tokens in and out of every request, without those read from a cache.
	Counted func(provider, model string, tokens int64)
	// Models are the models popcan.app publishes and when they were fetched, Advice what it recommends.
	Models func(ctx context.Context) (bundle.Models, int64, bool)
	Advice func(ctx context.Context) []bundle.Advice
	// Hints says whether the owner wants a word after a dear chat.
	Hints func(ctx context.Context) bool
}

type Service struct {
	q   *db.Queries
	now func() time.Time
	loc *time.Location
	cfg Config
}

func New(q *db.Queries, now func() time.Time, loc *time.Location) *Service {
	if loc == nil {
		loc = time.UTC
	}
	return &Service{q: q, now: now, loc: loc}
}

func (s *Service) Configure(c Config) *Service {
	s.cfg = c
	return s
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

func nonNeg(v int64) int64 { return min(max(v, 0), MaxTokens) }

func (s *Service) RecordTokens(ctx context.Context, t Tokens) error {
	in, out, cached, written := nonNeg(t.Input), nonNeg(t.Output), nonNeg(t.Cached), nonNeg(t.Written)
	if s.cfg.Counted != nil {
		s.cfg.Counted(t.Provider, t.Model, in+written+out)
	}
	var cost, saved, worth int64
	if p, ok := s.table(ctx).find(t.Provider, t.Model); ok && t.Plan {
		worth = sum(p.price, in, out, cached, written, t.TTL)
	} else if ok {
		cost, saved = request(p.price, in, out, cached, written, t.TTL)
	}
	row := db.AddUsageParams{Kind: KindModel, Subject: t.Provider, Model: t.Model, Requests: 1, Input: in + written, Output: out, Cached: cached, Written: written, Cost: cost, Saved: saved, Worth: worth}
	if t.Correction {
		row.Requests = 0
	}
	if t.Plan {
		row.PlanTokens = in + written + out
	}
	if err := s.add(ctx, row); err != nil {
		return err
	}
	switch t.Source {
	case KindTask, KindChat, KindClient:
		row.Kind, row.Subject, row.Label = t.Source, t.SourceID, t.Label
		return s.add(ctx, row)
	case KindSkill:
		// Requests of a skill's row are its runs.
		row.Kind, row.Subject, row.Model, row.Label, row.Requests = KindSkill, t.SourceID, "", t.Label, 0
		return s.add(ctx, row)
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

// NameChat puts a new title on everything a chat used.
func (s *Service) NameChat(ctx context.Context, id, title string) error {
	if err := s.q.NameChatUsage(ctx, db.NameChatUsageParams{Label: textcap.Line(title, 120), Subject: id}); err != nil {
		return ErrStorage
	}
	return nil
}

// ForgetChat takes the title of a deleted chat, which is what its owner wrote. The counts stay.
func (s *Service) ForgetChat(ctx context.Context, id string) error {
	if err := s.q.ForgetChatUsage(ctx, id); err != nil {
		return ErrStorage
	}
	return nil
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
	if err := s.q.ForgetGoneChatsUsage(ctx); err != nil {
		return ErrStorage
	}
	return nil
}

type UsageRow struct {
	Kind     string `json:"kind" enum:"model,task,chat,skill,client"`
	Subject  string `json:"subject"`
	Model    string `json:"model,omitempty"`
	Label    string `json:"label,omitempty" doc:"The name, or the title of a chat; a deleted chat has none"`
	Requests int64  `json:"requests"`
	Failed   int64  `json:"failed"`
	Input    int64  `json:"input"`
	Output   int64  `json:"output"`
	Cached   int64  `json:"cached"`
	Written  int64  `json:"written"`
	Cost     int64  `json:"cost"`
	Saved    int64  `json:"saved"`
	Seconds  int64  `json:"seconds"`
	Plan     int64  `json:"plan" doc:"Tokens of input and output an external agent used within the owner's plan; they have no cost"`
	Worth    int64  `json:"worth,omitempty" doc:"What the tokens of a plan would have cost with a key, in micro-dollars; nobody pays it"`
}

type UsageDay struct {
	Day      string `json:"day"`
	Model    string `json:"model"`
	Requests int64  `json:"requests"`
	Input    int64  `json:"input"`
	Output   int64  `json:"output"`
	Cached   int64  `json:"cached"`
	Cost     int64  `json:"cost"`
	Plan     int64  `json:"plan" doc:"Tokens of input and output used within the owner's plan of an external agent"`
	Worth    int64  `json:"worth,omitempty" doc:"What the tokens of a plan would have cost with a key"`
}

type UsageReport struct {
	From          string     `json:"from"`
	Today         string     `json:"today"`
	Rows          []UsageRow `json:"rows"`
	Daily         []UsageDay `json:"daily"`
	TokensToday   int64      `json:"tokensToday"`
	DailyBudget   int64      `json:"dailyBudget"`
	MonthFrom     string     `json:"monthFrom"`
	MonthCost     int64      `json:"monthCost"`
	MonthWorth    int64      `json:"monthWorth,omitempty" doc:"What the month's tokens of plans would have cost with a key; no part of the cost or the budget"`
	MonthlyBudget int64      `json:"monthlyBudget"`
	Prices        []Price    `json:"prices" doc:"The prices that hold now, also under the other names models were used by"`
	PricesInvalid bool       `json:"pricesInvalid"`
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
	local := now.In(s.loc)
	monthFrom := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, s.loc).Format(time.DateOnly)
	month, err := s.q.CostSince(ctx, monthFrom)
	if err != nil {
		return UsageReport{}, ErrStorage
	}
	prices := s.table(ctx)
	r := UsageReport{
		From: from, Today: s.day(now), Rows: make([]UsageRow, 0, len(sums)), Daily: make([]UsageDay, 0, len(daily)), TokensToday: today, DailyBudget: budget,
		MonthFrom: monthFrom, MonthCost: month.Cost, MonthWorth: month.Worth, Prices: prices.report(sums), PricesInvalid: prices.invalid,
	}
	if s.cfg.MonthlyBudget != nil {
		r.MonthlyBudget = max(s.cfg.MonthlyBudget(ctx), 0)
	}
	for _, v := range sums {
		r.Rows = append(r.Rows, UsageRow{Kind: v.Kind, Subject: v.Subject, Model: v.Model, Label: v.Label, Requests: v.Requests, Failed: v.Failed, Input: v.Input, Output: v.Output, Cached: v.Cached, Written: v.Written, Cost: v.Cost, Saved: v.Saved, Seconds: v.Seconds, Plan: v.PlanTokens, Worth: v.Worth})
	}
	for _, v := range daily {
		r.Daily = append(r.Daily, UsageDay{Day: v.Day, Model: v.Model, Requests: v.Requests, Input: v.Input, Output: v.Output, Cached: v.Cached, Cost: v.Cost, Plan: v.PlanTokens, Worth: v.Worth})
	}
	return r, nil
}

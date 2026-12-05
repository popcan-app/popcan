package wallet

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound    = errors.New("wallet: not found")
	ErrInvalid     = errors.New("wallet: invalid")
	ErrFull        = errors.New("wallet: too many items")
	ErrUnavailable = errors.New("wallet: actions are not connected")
)

type Kind string

const (
	KindCard         Kind = "card"
	KindOrder        Kind = "order"
	KindTicket       Kind = "ticket"
	KindSubscription Kind = "subscription"
	KindReceipt      Kind = "receipt"
	KindGiftcard     Kind = "giftcard"
	KindPass         Kind = "pass"
	KindPromo        Kind = "promo"
	KindOffer        Kind = "offer"
)

var Kinds = []Kind{KindCard, KindOrder, KindTicket, KindSubscription, KindReceipt, KindGiftcard, KindPass, KindPromo, KindOffer}

var statuses = []string{"active", "done", "later", "expired", "archived"}

const (
	maxItems    = 5000
	maxData     = 16 << 10
	maxFields   = 24
	maxSteps    = 12
	maxLines    = 100
	keepTx      = 200
	maxNeeds    = 20
	maxNumber   = 128
	actionRefRe = 200
)

type WalletPair struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type WalletData struct {
	Fields   []WalletPair `json:"fields,omitempty"`
	Steps    []string     `json:"steps,omitempty"`
	Step     int          `json:"step,omitempty"`
	Lines    []WalletPair `json:"lines,omitempty"`
	Total    string       `json:"total,omitempty"`
	Progress int          `json:"progress,omitempty"`
	Tier     string       `json:"tier,omitempty"`
	TierNext string       `json:"tierNext,omitempty"`
	Stamps   []int        `json:"stamps,omitempty"`
	Price    string       `json:"price,omitempty"`
	Period   string       `json:"period,omitempty" enum:"month,year,"`
	Terms    []string     `json:"terms,omitempty"`
	Note     string       `json:"note,omitempty"`
}

type WalletActor struct {
	Kind string `json:"kind" enum:"you,agent,skill,task,mcp"`
	Name string `json:"name,omitempty"`
}

type WalletItem struct {
	ID         string      `json:"id"`
	Kind       Kind        `json:"kind" enum:"card,order,ticket,subscription,receipt,giftcard,pass,promo,offer"`
	ParentID   string      `json:"parentId,omitempty"`
	Title      string      `json:"title"`
	Subtitle   string      `json:"subtitle,omitempty"`
	App        string      `json:"app,omitempty"`
	Color      string      `json:"color,omitempty"`
	Number     string      `json:"number,omitempty"`
	CodeFormat string      `json:"codeFormat" enum:"none,barcode,qr"`
	Balance    string      `json:"balance,omitempty"`
	Unit       string      `json:"unit,omitempty"`
	Status     string      `json:"status" enum:"active,done,later,expired,archived"`
	Deadline   int64       `json:"deadline,omitempty"`
	Action     string      `json:"action,omitempty"`
	HasAction  bool        `json:"hasAction"`
	StashSlug  string      `json:"stashSlug,omitempty"`
	Data       WalletData  `json:"data"`
	By         WalletActor `json:"by"`
	Device     string      `json:"device,omitempty"`
	CreatedAt  int64       `json:"createdAt"`
	UpdatedAt  int64       `json:"updatedAt"`
}

type WalletTx struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Kind   string `json:"kind,omitempty"`
	What   string `json:"what"`
	Amount string `json:"amount,omitempty"`
}

type WalletInput struct {
	Kind       Kind       `json:"kind" enum:"card,order,ticket,subscription,receipt,giftcard,pass,promo,offer"`
	ParentID   string     `json:"parentId,omitempty" maxLength:"40"`
	Title      string     `json:"title" maxLength:"200"`
	Subtitle   string     `json:"subtitle,omitempty" maxLength:"300"`
	App        string     `json:"app,omitempty" maxLength:"120"`
	Color      string     `json:"color,omitempty" maxLength:"20"`
	Number     string     `json:"number,omitempty" maxLength:"128"`
	CodeFormat string     `json:"codeFormat,omitempty" enum:"none,barcode,qr,"`
	Balance    string     `json:"balance,omitempty" maxLength:"40"`
	Unit       string     `json:"unit,omitempty" maxLength:"20"`
	Status     string     `json:"status,omitempty" enum:"active,done,later,expired,archived,"`
	Deadline   int64      `json:"deadline,omitempty" minimum:"0"`
	Action     string     `json:"action,omitempty" maxLength:"60"`
	ActionRef  string     `json:"actionRef,omitempty" maxLength:"200"`
	StashSlug  string     `json:"stashSlug,omitempty" maxLength:"64"`
	Data       WalletData `json:"data"`
	Device     string     `json:"device,omitempty" maxLength:"120"`
}

type ActionRunner interface {
	Run(ctx context.Context, ref, itemID string) error
}

type Service struct {
	st  *store.Store
	now func() time.Time

	mu     sync.RWMutex
	runner ActionRunner
}

func New(st *store.Store, now func() time.Time) *Service {
	return &Service{st: st, now: now}
}

func (s *Service) SetRunner(r ActionRunner) {
	s.mu.Lock()
	s.runner = r
	s.mu.Unlock()
}

func pairs(in []WalletPair, n int) []WalletPair {
	out := make([]WalletPair, 0, min(len(in), n))
	for _, p := range in {
		if len(out) == n {
			break
		}
		l := textcap.Line(p.Label, 80)
		if l == "" {
			continue
		}
		out = append(out, WalletPair{Label: l, Value: textcap.Line(p.Value, 300)})
	}
	return out
}

func cleanData(d WalletData) (WalletData, error) {
	out := WalletData{
		Fields: pairs(d.Fields, maxFields), Steps: textcap.List(d.Steps, maxSteps, 60), Lines: pairs(d.Lines, maxLines),
		Total: textcap.Line(d.Total, 40), Progress: min(max(d.Progress, 0), 100), Tier: textcap.Line(d.Tier, 60),
		TierNext: textcap.Line(d.TierNext, 60), Price: textcap.Line(d.Price, 40), Terms: textcap.List(d.Terms, 12, 300),
		Note: textcap.Clean(d.Note, 2000),
	}
	if d.Period == "month" || d.Period == "year" {
		out.Period = d.Period
	}
	if len(out.Steps) > 0 {
		out.Step = min(max(d.Step, 0), len(out.Steps)-1)
	}
	if len(d.Stamps) == 2 && d.Stamps[1] > 0 && d.Stamps[1] <= 50 && d.Stamps[0] >= 0 && d.Stamps[0] <= d.Stamps[1] {
		out.Stamps = []int{d.Stamps[0], d.Stamps[1]}
	}
	if len(jsonOf(out)) > maxData {
		return WalletData{}, ErrInvalid
	}
	return out, nil
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type clean struct {
	title, subtitle, app, color, number, format, balance, unit, status, action, ref, slug, device string
	data                                                                                          WalletData
}

func normalize(in WalletInput) (clean, error) {
	c := clean{
		title: textcap.Line(in.Title, 200), subtitle: textcap.Line(in.Subtitle, 300), app: textcap.Line(in.App, 120),
		color: textcap.Line(in.Color, 20), number: textcap.Line(in.Number, maxNumber), format: in.CodeFormat,
		balance: textcap.Line(in.Balance, 40), unit: textcap.Line(in.Unit, 20), status: in.Status,
		action: textcap.Line(in.Action, 60), ref: textcap.Line(in.ActionRef, actionRefRe), slug: textcap.Line(in.StashSlug, 64),
		device: textcap.Line(in.Device, 120),
	}
	if c.title == "" || !slices.Contains(Kinds, in.Kind) {
		return clean{}, ErrInvalid
	}
	if c.format == "" {
		c.format = "none"
	}
	if c.format != "none" && c.format != "barcode" && c.format != "qr" {
		return clean{}, ErrInvalid
	}
	if c.format == "barcode" {
		for _, r := range c.number {
			if r < 32 || r > 126 {
				return clean{}, ErrInvalid
			}
		}
	}
	if c.status == "" {
		c.status = "active"
	}
	if !slices.Contains(statuses, c.status) {
		return clean{}, ErrInvalid
	}
	d, err := cleanData(in.Data)
	if err != nil {
		return clean{}, err
	}
	c.data = d
	return c, nil
}

func (s *Service) Create(ctx context.Context, in WalletInput, by WalletActor) (WalletItem, error) {
	c, err := normalize(in)
	if err != nil {
		return WalletItem{}, err
	}
	if in.Kind == KindOffer {
		p, err := s.st.Q.WalletGet(ctx, in.ParentID)
		if err != nil || p.Kind != string(KindCard) {
			return WalletItem{}, ErrInvalid
		}
	} else if in.ParentID != "" {
		return WalletItem{}, ErrInvalid
	}
	if n, err := s.st.Q.WalletCount(ctx); err != nil {
		return WalletItem{}, err
	} else if n >= maxItems {
		return WalletItem{}, ErrFull
	}
	now := s.now().Unix()
	id := ids.New("wal_")
	if err := s.st.Q.WalletInsert(ctx, db.WalletInsertParams{
		ID: id, Kind: string(in.Kind), ParentID: in.ParentID, Title: c.title, Subtitle: c.subtitle, App: c.app, Color: c.color,
		Number: c.number, CodeFormat: c.format, Balance: c.balance, Unit: c.unit, Status: c.status, Deadline: in.Deadline,
		Action: c.action, ActionRef: c.ref, StashSlug: c.slug, Data: jsonOf(c.data), ByKind: by.Kind, ByName: by.Name,
		Device: c.device, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return WalletItem{}, err
	}
	return s.Get(ctx, id)
}

func toItem(r db.WalletItem) WalletItem {
	it := WalletItem{
		ID: r.ID, Kind: Kind(r.Kind), ParentID: r.ParentID, Title: r.Title, Subtitle: r.Subtitle, App: r.App, Color: r.Color,
		Number: r.Number, CodeFormat: r.CodeFormat, Balance: r.Balance, Unit: r.Unit, Status: r.Status, Deadline: r.Deadline,
		Action: r.Action, HasAction: r.ActionRef != "", StashSlug: r.StashSlug, By: WalletActor{Kind: r.ByKind, Name: r.ByName},
		Device: r.Device, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	_ = json.Unmarshal([]byte(r.Data), &it.Data)
	return it
}

func (s *Service) Get(ctx context.Context, id string) (WalletItem, error) {
	r, err := s.st.Q.WalletGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return WalletItem{}, ErrNotFound
	}
	if err != nil {
		return WalletItem{}, err
	}
	return toItem(r), nil
}

func (s *Service) Update(ctx context.Context, id string, in WalletInput) (WalletItem, error) {
	cur, err := s.Get(ctx, id)
	if err != nil {
		return WalletItem{}, err
	}
	in.Kind = cur.Kind
	c, err := normalize(in)
	if err != nil {
		return WalletItem{}, err
	}
	if err := s.st.Q.WalletUpdate(ctx, db.WalletUpdateParams{
		Title: c.title, Subtitle: c.subtitle, App: c.app, Color: c.color, Number: c.number, CodeFormat: c.format, Balance: c.balance,
		Unit: c.unit, Status: c.status, Deadline: in.Deadline, Action: c.action, ActionRef: c.ref, StashSlug: c.slug,
		Data: jsonOf(c.data), Device: c.device, UpdatedAt: s.now().Unix(), ID: id,
	}); err != nil {
		return WalletItem{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) SetStatus(ctx context.Context, id, status string) error {
	if !slices.Contains(statuses, status) {
		return ErrInvalid
	}
	n, err := s.st.Q.WalletSetStatus(ctx, db.WalletSetStatusParams{Status: status, UpdatedAt: s.now().Unix(), ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		n, err := q.WalletDelete(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return q.WalletDeleteChildren(ctx, id)
	})
}

type WalletListResult struct {
	Items []WalletItem `json:"items"`
	Next  string       `json:"next,omitempty"`
}

func (s *Service) List(ctx context.Context, kind Kind, parent, cursor string, limit int) (WalletListResult, error) {
	if !slices.Contains(Kinds, kind) {
		return WalletListResult{}, ErrInvalid
	}
	c, ok := page.Parse(cursor)
	if !ok {
		return WalletListResult{}, ErrInvalid
	}
	if c.ID == "" {
		c.ID = "\U0010FFFF"
	}
	lim := page.Limit(limit)
	rows, err := s.st.Q.WalletList(ctx, db.WalletListParams{Kind: string(kind), ParentID: parent, BeforeAt: c.At, BeforeID: c.ID, Lim: int64(lim) + 1})
	if err != nil {
		return WalletListResult{}, err
	}
	res := WalletListResult{Items: make([]WalletItem, 0, len(rows))}
	if len(rows) > lim {
		rows = rows[:lim]
		res.Next = page.Cursor{At: rows[lim-1].CreatedAt, ID: rows[lim-1].ID}.String()
	}
	for _, r := range rows {
		res.Items = append(res.Items, toItem(r))
	}
	return res, nil
}

type WalletSummary struct {
	Counts map[string]int `json:"counts"`
	Total  int            `json:"total"`
	Needs  []WalletItem   `json:"needs"`
}

func (s *Service) Summary(ctx context.Context) (WalletSummary, error) {
	out := WalletSummary{Counts: map[string]int{}, Needs: []WalletItem{}}
	counts, err := s.st.Q.WalletKindCounts(ctx)
	if err != nil {
		return out, err
	}
	for _, c := range counts {
		out.Counts[c.Kind] = int(c.N)
		if c.Kind != string(KindOffer) {
			out.Total += int(c.N)
		}
	}
	needs, err := s.st.Q.WalletNeeds(ctx, maxNeeds)
	if err != nil {
		return out, err
	}
	for _, r := range needs {
		out.Needs = append(out.Needs, toItem(r))
	}
	return out, nil
}

func (s *Service) NeedsCount(ctx context.Context) int {
	n, err := s.st.Q.WalletNeeds(ctx, maxNeeds)
	if err != nil {
		return 0
	}
	return len(n)
}

func (s *Service) AddTx(ctx context.Context, id string, tx WalletTx) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	what := textcap.Line(tx.What, 200)
	if what == "" {
		return ErrInvalid
	}
	at := tx.At
	if at <= 0 {
		at = s.now().Unix()
	}
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.WalletAddTx(ctx, db.WalletAddTxParams{ItemID: id, At: at, Kind: textcap.Line(tx.Kind, 40), What: what, Amount: textcap.Line(tx.Amount, 40)}); err != nil {
			return err
		}
		rows, err := q.WalletTx(ctx, db.WalletTxParams{ItemID: id, Limit: keepTx + 1})
		if err == nil && len(rows) > keepTx {
			oldest := rows[keepTx-1].ID
			return q.WalletPruneTx(ctx, db.WalletPruneTxParams{ItemID: id, ID: oldest})
		}
		return nil
	})
}

func (s *Service) Transactions(ctx context.Context, id string, limit int) ([]WalletTx, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.st.Q.WalletTx(ctx, db.WalletTxParams{ItemID: id, Limit: int64(page.Limit(limit))})
	if err != nil {
		return nil, err
	}
	out := make([]WalletTx, 0, len(rows))
	for _, r := range rows {
		out = append(out, WalletTx{ID: r.ID, At: r.At, Kind: r.Kind, What: r.What, Amount: r.Amount})
	}
	return out, nil
}

func (s *Service) RunAction(ctx context.Context, id string) error {
	r, err := s.st.Q.WalletGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if r.ActionRef == "" {
		return ErrInvalid
	}
	s.mu.RLock()
	run := s.runner
	s.mu.RUnlock()
	if run == nil {
		return ErrUnavailable
	}
	if err := run.Run(ctx, r.ActionRef, r.ID); err != nil {
		return ErrUnavailable
	}
	return nil
}

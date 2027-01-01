package wallet

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/bell"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotApproved = errors.New("wallet: the skill function is not approved")
	ErrNotFound    = errors.New("wallet: not found")
	ErrInvalid     = errors.New("wallet: invalid")
	ErrFull        = errors.New("wallet: too many items")
	ErrUnavailable = errors.New("wallet: actions are not connected")
	ErrPaused      = errors.New("wallet: the app this item comes from is not installed on the phone")
	ErrBusy        = errors.New("wallet: action already started")
	ErrOwnerOnly   = errors.New("wallet: owner only")
)

func invalid(why string) error { return fmt.Errorf("%w: %s", ErrInvalid, why) }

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
	maxItems     = 5000 // without offers
	maxAllOffers = 20000
	maxData      = 16 << 10
	maxFields    = 24
	maxSteps     = 12
	maxLines     = 100
	keepTx       = 200
	maxNeeds     = 20
	maxNumber    = 128
	maxCode      = 1024
	actionRefRe  = 200
	maxSecret    = 256
	maxAmount    = 1e12
	maxStarted   = 256
	actWindow    = time.Minute
	maxDetails   = 4000

	maxCategories = 40
	maxCategoryID = 64
)

const LocalKeepTrial = "keepTrial"

var ActionNames = []string{"activate", "cancel", "cancelTrial", "checkout", "extend", "redeem", "refresh", "return", "stop", "topUp", "track"}

var MoneyActions = []string{"checkout", "extend", "redeem", "topUp"}

func MoneyAction(name string) bool { return slices.Contains(MoneyActions, name) }

var (
	refRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}#[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	packageRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	sourceRe  = regexp.MustCompile(`^(mail|sms|notification|web|agent):[A-Za-z0-9_.:@-]{1,150}$`)
)

type WalletPair struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Qty   string `json:"qty,omitempty"`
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

	Headline      string  `json:"headline,omitempty"`
	Carrier       string  `json:"carrier,omitempty"`
	Tracking      string  `json:"tracking,omitempty"`
	Locker        string  `json:"locker,omitempty"`
	PickupDays    int     `json:"pickupDays,omitempty"`
	ReturnDays    int     `json:"returnDays,omitempty"`
	Warranty      string  `json:"warranty,omitempty"`
	WarrantyUntil int64   `json:"warrantyUntil,omitempty"`
	Left          float64 `json:"left,omitempty"`
	Of            float64 `json:"of,omitempty"`
	Trial         bool    `json:"trial,omitempty"`
	TrialKept     bool    `json:"trialKept,omitempty"`
	Usage         string  `json:"usage,omitempty"`
	IdleDays      int     `json:"idleDays,omitempty"`
	Spent         string  `json:"spent,omitempty"`
	YearTotal     string  `json:"yearTotal,omitempty"`
	OfferKind     string  `json:"offerKind,omitempty" enum:"activate,code,coupon,info,"`
	Badge         string  `json:"badge,omitempty"`
	Tone          string  `json:"tone,omitempty" enum:"neutral,primary,agent,ok,warn,danger,"`
	Live          bool    `json:"live,omitempty"`
	Found         string  `json:"found,omitempty"`
	Image         string  `json:"image,omitempty" doc:"asset:<sha256> of an offer's or promo's picture"`
	Logo          string  `json:"logo,omitempty" doc:"asset:<sha256> of a card's logo"`
	Details       string  `json:"details,omitempty" doc:"Longer text: what the offer gives and how to use it"`

	Type       string           `json:"type,omitempty" enum:"product,coupon,challenge,points,ticket," doc:"Of an offer; product when left out"`
	Category   string           `json:"category,omitempty" doc:"Of an offer: the id of one of its card's categories"`
	OldPrice   string           `json:"oldPrice,omitempty" doc:"As the shop prints it"`
	Discount   int              `json:"discount,omitempty" doc:"Percent, 1 to 99"`
	Points     int              `json:"points,omitempty" doc:"What a challenge gives, or an offer of the type points costs"`
	State      string           `json:"state,omitempty" enum:"on,off," doc:"Only when the shop wants the offer switched on"`
	Personal   bool             `json:"personal,omitempty"`
	From       int64            `json:"from,omitempty" doc:"Unix seconds; the offer cannot be used before"`
	Categories []WalletCategory `json:"categories,omitempty" doc:"Of a card: the categories of its offers in the order of the shop"`
}

type WalletCategory struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image,omitempty" doc:"asset:<sha256>; stands in for an offer without a picture"`
}

type WalletActor struct {
	Kind string `json:"kind" enum:"you,agent,skill,task,mcp"`
	Name string `json:"name,omitempty"`
}

type WalletItem struct {
	ID           string      `json:"id"`
	Kind         Kind        `json:"kind" enum:"card,order,ticket,subscription,receipt,giftcard,pass,promo,offer"`
	ParentID     string      `json:"parentId,omitempty"`
	Title        string      `json:"title"`
	Subtitle     string      `json:"subtitle,omitempty"`
	App          string      `json:"app,omitempty"`
	Color        string      `json:"color,omitempty"`
	Number       string      `json:"number,omitempty" doc:"What is printed on the card: the card or coupon number"`
	CodeValue    string      `json:"codeValue,omitempty" doc:"What the code encodes when it differs from the number, for example a time-stamped QR payload"`
	CodeFormat   string      `json:"codeFormat" enum:"none,qr,aztec,pdf417,datamatrix,code128,code39,code93,ean13,ean8,upca,upce,itf,codabar"`
	Code         *WalletCode `json:"code,omitempty" doc:"codeValue, or else the number, drawn in codeFormat (a QR code when codeFormat is none)"`
	Key          string      `json:"key,omitempty" doc:"The external key the agent, skill or MCP client that keeps the item gave it"`
	owner        string
	Balance      string            `json:"balance,omitempty"`
	Unit         string            `json:"unit,omitempty"`
	BalanceValue string            `json:"balanceValue,omitempty" doc:"The balance's money value, for example €3.35"`
	Status       string            `json:"status" enum:"active,done,later,expired,archived"`
	Deadline     int64             `json:"deadline,omitempty"`
	Action       string            `json:"action,omitempty"`
	HasAction    bool              `json:"hasAction"`
	ActionRef    string            `json:"actionRef,omitempty"`
	Actions      []string          `json:"actions"`
	ActionRefs   map[string]string `json:"actionRefs"`
	Failing      []string          `json:"failingActions,omitempty" doc:"Actions whose last run failed"`
	Look         *WalletLook       `json:"look,omitempty" doc:"The app's icon and colour, read by the server from the item's package (an offer without one takes its card's)"`
	Paused       bool              `json:"paused,omitempty" doc:"The skill that keeps the item is paused, or its app is not installed: the item is shown apart and its actions are off"`
	Package      string            `json:"package,omitempty"`
	SourceRef    string            `json:"sourceRef,omitempty"`
	HasSecret    bool              `json:"hasSecret"`
	StashSlug    string            `json:"stashSlug,omitempty"`
	Table        *WalletTable      `json:"table,omitempty" doc:"The big table behind the item, when the view of a skill that draws it names one"`
	Data         WalletData        `json:"data"`
	By           WalletActor       `json:"by"`
	Profile      int               `json:"profile,omitempty"`
	CreatedAt    int64             `json:"createdAt"`
	UpdatedAt    int64             `json:"updatedAt"`
}

// WalletTable is what views-table needs to open the table of an item.
type WalletTable struct {
	Skill string `json:"skill"`
	View  string `json:"view"`
	Item  string `json:"item"`
	Title string `json:"title,omitempty"`
	// Inline: the table says what its rows are, so the page shows the last ones itself.
	Inline bool `json:"inline,omitempty" doc:"Its last rows are shown on the page of the item; without it the table opens with a button"`
}

type WalletTx struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Kind   string `json:"kind,omitempty"`
	What   string `json:"what"`
	Amount string `json:"amount,omitempty"`
}

type WalletInput struct {
	Kind         Kind       `json:"kind" enum:"card,order,ticket,subscription,receipt,giftcard,pass,promo,offer"`
	ParentID     string     `json:"parentId,omitempty" maxLength:"40"`
	Title        string     `json:"title" maxLength:"200"`
	Subtitle     string     `json:"subtitle,omitempty" maxLength:"300"`
	App          string     `json:"app,omitempty" maxLength:"120"`
	Color        string     `json:"color,omitempty" maxLength:"20"`
	Number       string     `json:"number,omitempty" maxLength:"128" doc:"What is printed on the card: the card or coupon number"`
	CodeValue    string     `json:"codeValue,omitempty" maxLength:"1024" doc:"What the code encodes when it differs from the number; never printed"`
	CodeFormat   string     `json:"codeFormat,omitempty" enum:"none,qr,aztec,pdf417,datamatrix,code128,code39,code93,ean13,ean8,upca,upce,itf,codabar,"`
	Balance      string     `json:"balance,omitempty" maxLength:"40"`
	Unit         string     `json:"unit,omitempty" maxLength:"20"`
	BalanceValue string     `json:"balanceValue,omitempty" maxLength:"40" doc:"The balance's money value, for example €3.35"`
	Status       string     `json:"status,omitempty" enum:"active,done,later,expired,archived,"`
	Deadline     int64      `json:"deadline,omitempty" minimum:"0"`
	Action       string     `json:"action,omitempty" maxLength:"60"`
	ActionRef    *string    `json:"actionRef,omitempty" maxLength:"200"`
	StashSlug    string     `json:"stashSlug,omitempty" maxLength:"64"`
	Data         WalletData `json:"data"`
	Profile      int        `json:"profile,omitempty" minimum:"0" maximum:"999"`

	Actions   map[string]string `json:"actions,omitempty" maxProperties:"11"`
	Package   *string           `json:"package,omitempty" maxLength:"200"`
	SourceRef *string           `json:"sourceRef,omitempty" maxLength:"160"`
	Secret    *string           `json:"secret,omitempty" maxLength:"256"`
}

type ActRequest struct {
	Ref    string
	Item   string
	Action string
}

type ActionRunner interface {
	Run(ctx context.Context, req ActRequest) error
}

type Launcher interface {
	LaunchApp(ctx context.Context, pkg string, profile int) error
}

type Service struct {
	st  *store.Store
	now func() time.Time

	mu       sync.RWMutex
	runner   ActionRunner
	launcher Launcher
	secrets  secrets.Store
	started  map[string]int64
	health   func(ctx context.Context, refs []string) map[string]bool
	assets   AssetChecker
	looker   Looker
	paused   PausedCheck
	tables   Tables

	boot    string
	changes atomic.Int64
	bell    bell.Bell
}

type WalletChanges struct {
	Stamp string `json:"stamp" doc:"Changes whenever an item, an offer or a transaction is written"`
}

func (s *Service) Changes() WalletChanges {
	return WalletChanges{Stamp: s.boot + "-" + strconv.FormatInt(s.changes.Load(), 10)}
}

func (s *Service) SetHealth(h func(ctx context.Context, refs []string) map[string]bool) {
	s.mu.Lock()
	s.health = h
	s.mu.Unlock()
}

func (s *Service) markFailing(ctx context.Context, items []WalletItem) {
	s.mu.RLock()
	h := s.health
	s.mu.RUnlock()
	if h == nil {
		return
	}
	var refs []string
	for _, it := range items {
		for _, ref := range it.ActionRefs {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return
	}
	failing := h(ctx, refs)
	for i := range items {
		for _, name := range slices.Sorted(maps.Keys(items[i].ActionRefs)) {
			if failing[items[i].ActionRefs[name]] {
				items[i].Failing = append(items[i].Failing, name)
			}
		}
	}
}

// PausedCheck says whether items an owner key keeps for an app are paused: the composition root
// answers from the skills (skill:<slug> paused or held) and the installed apps (no device has pkg).
type PausedCheck func(ctx context.Context, owner, pkg string) bool

func (s *Service) SetPaused(p PausedCheck) {
	s.mu.Lock()
	s.paused = p
	s.mu.Unlock()
}

func (s *Service) isPaused(ctx context.Context, byKind, owner, pkg string) bool {
	s.mu.RLock()
	p := s.paused
	s.mu.RUnlock()
	return p != nil && byKind != "you" && p(ctx, owner, pkg)
}

func (s *Service) markPaused(ctx context.Context, items []WalletItem) {
	for i := range items {
		items[i].Paused = s.isPaused(ctx, items[i].By.Kind, items[i].owner, items[i].Package)
	}
}

// Tables answers which items have a big table behind them, by the owner key and the key of the item. It is asked on
// every look at the Wallet, also an empty one.
type Tables func(ctx context.Context) func(owner, key string) *WalletTable

func (s *Service) SetTables(t Tables) {
	s.mu.Lock()
	s.tables = t
	s.mu.Unlock()
}

func (s *Service) markTables(ctx context.Context, items []WalletItem) {
	s.mu.RLock()
	t := s.tables
	s.mu.RUnlock()
	if t == nil {
		return
	}
	of := t(ctx)
	for i := range items {
		if items[i].Key != "" {
			items[i].Table = of(items[i].owner, items[i].Key)
		}
	}
}

func New(st *store.Store, now func() time.Time) *Service {
	return &Service{st: st, now: now, started: map[string]int64{}, boot: ids.New("")}
}

func (s *Service) SetRunner(r ActionRunner) {
	s.mu.Lock()
	s.runner = r
	s.mu.Unlock()
}

func (s *Service) SetLauncher(l Launcher) {
	s.mu.Lock()
	s.launcher = l
	s.mu.Unlock()
}

func (s *Service) SetSecrets(st secrets.Store) {
	s.mu.Lock()
	s.secrets = st
	s.mu.Unlock()
}

func (s *Service) secretStore() secrets.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.secrets
}

func amount(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	return math.Min(v, maxAmount)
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
		out = append(out, WalletPair{Label: l, Value: textcap.Line(p.Value, 300), Qty: textcap.Line(p.Qty, 20)})
	}
	return out
}

func cleanData(d WalletData) (WalletData, error) {
	out := WalletData{
		Fields: pairs(d.Fields, maxFields), Steps: textcap.List(d.Steps, maxSteps, 60), Lines: pairs(d.Lines, maxLines),
		Total: textcap.Line(d.Total, 40), Progress: min(max(d.Progress, 0), 100), Tier: textcap.Line(d.Tier, 60),
		TierNext: textcap.Line(d.TierNext, 60), Price: textcap.Line(d.Price, 40), Terms: textcap.List(d.Terms, 12, 300),
		Note: textcap.Clean(d.Note, 2000),

		Headline: textcap.Line(d.Headline, 120), Carrier: textcap.Line(d.Carrier, 80), Tracking: textcap.Line(d.Tracking, 80),
		Locker: textcap.Line(d.Locker, 20), PickupDays: min(max(d.PickupDays, 0), 60), ReturnDays: min(max(d.ReturnDays, 0), 730),
		Warranty: textcap.Line(d.Warranty, 80), WarrantyUntil: max(d.WarrantyUntil, 0), Left: amount(d.Left), Of: amount(d.Of),
		Trial: d.Trial, TrialKept: d.TrialKept && d.Trial, Usage: textcap.Line(d.Usage, 120), IdleDays: min(max(d.IdleDays, 0), 3650),
		Spent: textcap.Line(d.Spent, 40), YearTotal: textcap.Line(d.YearTotal, 40), Badge: textcap.Line(d.Badge, 12),
		Live: d.Live, Found: textcap.Line(d.Found, 120), Details: textcap.Clean(d.Details, maxDetails),

		Category: textcap.Line(d.Category, maxCategoryID), OldPrice: textcap.Line(d.OldPrice, 40), Points: max(d.Points, 0),
		Personal: d.Personal, From: max(d.From, 0),
	}
	if slices.Contains(OfferTypes, d.Type) {
		out.Type = d.Type
	}
	if d.State == "on" || d.State == "off" {
		out.State = d.State
	}
	if d.Discount >= 1 && d.Discount <= 99 {
		out.Discount = d.Discount
	}
	if len(d.Categories) > maxCategories {
		return WalletData{}, invalid(fmt.Sprintf("a card has at most %d categories", maxCategories))
	}
	for _, c := range d.Categories {
		c = WalletCategory{ID: textcap.Line(c.ID, maxCategoryID), Name: textcap.Line(c.Name, 60), Image: c.Image}
		if c.ID == "" || c.Name == "" {
			return WalletData{}, invalid("a category has an id and a name")
		}
		if slices.ContainsFunc(out.Categories, func(o WalletCategory) bool { return o.ID == c.ID }) {
			return WalletData{}, invalid(fmt.Sprintf("two categories have the id %q", c.ID))
		}
		if _, ok := assets.ParseRef(c.Image); c.Image != "" && !ok {
			return WalletData{}, invalid("the image of a category is an asset:<sha256> reference from assets_save")
		}
		out.Categories = append(out.Categories, c)
	}
	for _, ref := range []struct {
		in  string
		out *string
	}{{d.Image, &out.Image}, {d.Logo, &out.Logo}} {
		if ref.in == "" {
			continue
		}
		if _, ok := assets.ParseRef(ref.in); !ok {
			return WalletData{}, invalid("image and logo are asset:<sha256> references from assets_save")
		}
		*ref.out = ref.in
	}
	if out.Of > 0 && out.Left > out.Of {
		out.Left = out.Of
	}
	if d.Period == "month" || d.Period == "year" {
		out.Period = d.Period
	}
	if slices.Contains([]string{"activate", "code", "coupon", "info"}, d.OfferKind) {
		out.OfferKind = d.OfferKind
	}
	if slices.Contains([]string{"neutral", "primary", "agent", "ok", "warn", "danger"}, d.Tone) {
		out.Tone = d.Tone
	}
	if len(out.Steps) > 0 {
		out.Step = min(max(d.Step, 0), len(out.Steps)-1)
	}
	if len(d.Stamps) == 2 && d.Stamps[1] > 0 && d.Stamps[1] <= 50 && d.Stamps[0] >= 0 && d.Stamps[0] <= d.Stamps[1] {
		out.Stamps = []int{d.Stamps[0], d.Stamps[1]}
	}
	if len(jsonOf(out)) > maxData {
		return WalletData{}, invalid("data is larger than 16 KiB")
	}
	return out, nil
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type clean struct {
	title, subtitle, app, color, number, format, balance, unit, status, action, ref, slug string
	actions, pkg, source, codeValue, balanceValue                                         string
	profile                                                                               int
	data                                                                                  WalletData
}

func cleanActions(in map[string]string) (string, error) {
	out := make(map[string]string, len(in))
	for name, ref := range in {
		if !slices.Contains(ActionNames, name) || !refRe.MatchString(ref) {
			return "", invalid("actions map names from the closed list to skill refs slug#fn")
		}
		out[name] = ref
	}
	return jsonOf(out), nil
}

func cleanSecret(v string) (string, bool) {
	if v == "" || !textcap.Valid(v, maxSecret) {
		return "", false
	}
	for _, r := range v {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return "", false
		}
	}
	return v, true
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func codeFormat(f string) (string, error) {
	switch f {
	case "", "none":
		return "none", nil
	}
	if !slices.Contains(barcode.Formats, barcode.Format(f)) {
		return "", invalid("unknown codeFormat")
	}
	return f, nil
}

func Validate(in WalletInput) error {
	_, err := normalize(in)
	return err
}

func normalize(in WalletInput) (clean, error) {
	c := clean{
		title: textcap.Line(in.Title, 200), subtitle: textcap.Line(in.Subtitle, 300), app: textcap.Line(in.App, 120),
		color: textcap.Line(in.Color, 20), number: textcap.Line(in.Number, maxNumber), format: in.CodeFormat,
		balance: textcap.Line(in.Balance, 40), unit: textcap.Line(in.Unit, 20), status: in.Status,
		action: textcap.Line(in.Action, 60), ref: deref(in.ActionRef), slug: textcap.Line(in.StashSlug, 64),
		profile: in.Profile, balanceValue: textcap.Line(in.BalanceValue, 40),
	}
	if !deviceapi.ValidProfileUser(c.profile) {
		return clean{}, invalid("profile must be between 0 and 999")
	}
	if c.title == "" {
		return clean{}, invalid("title is empty")
	}
	if strings.TrimSpace(in.CodeValue) != "" {
		if !textcap.Valid(in.CodeValue, maxCode) {
			return clean{}, invalid("codeValue is longer than 1024 characters or not UTF-8 text")
		}
		c.codeValue = in.CodeValue
	}
	if !slices.Contains(Kinds, in.Kind) {
		return clean{}, invalid("unknown kind")
	}
	pkg, source := deref(in.Package), deref(in.SourceRef)
	if pkg != "" && (len(pkg) > 200 || !packageRe.MatchString(pkg)) {
		return clean{}, invalid("package is not an Android package name")
	}
	if source != "" && !sourceRe.MatchString(source) {
		return clean{}, invalid("sourceRef is mail:, sms:, notification:, web: or agent: and an id")
	}
	if c.ref != "" && (len(c.ref) > actionRefRe || !refRe.MatchString(c.ref)) {
		return clean{}, invalid("actionRef is slug#fn")
	}
	if in.Secret != nil && *in.Secret != "" {
		if _, ok := cleanSecret(*in.Secret); !ok {
			return clean{}, invalid("secret has control characters or is too long")
		}
	}
	acts, err := cleanActions(in.Actions)
	if err != nil {
		return clean{}, err
	}
	c.actions, c.pkg, c.source = acts, pkg, source
	if c.format, err = codeFormat(c.format); err != nil {
		return clean{}, err
	}
	if payload := encoded(c.codeValue, c.number); c.format != "none" && payload != "" {
		if _, err := barcode.Encode(barcode.Format(c.format), payload, barcode.Options{}); err != nil {
			return clean{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	if c.status == "" {
		c.status = "active"
	}
	if !slices.Contains(statuses, c.status) {
		return clean{}, invalid("unknown status")
	}
	d, err := cleanData(in.Data)
	if err != nil {
		return clean{}, err
	}
	c.data = d
	return c, nil
}

func (s *Service) Create(ctx context.Context, in WalletInput, by WalletActor) (WalletItem, error) {
	return s.create(ctx, in, by, "", "")
}

func (s *Service) create(ctx context.Context, in WalletInput, by WalletActor, owner, key string) (WalletItem, error) {
	c, err := normalize(in)
	if err != nil {
		return WalletItem{}, err
	}
	if in.Kind == KindOffer {
		p, err := s.st.Q.WalletGet(ctx, in.ParentID)
		if err != nil || p.Kind != string(KindCard) {
			return WalletItem{}, invalid("an offer needs parentId of a card")
		}
		if err := inCategories(p, c.data.Category); err != nil {
			return WalletItem{}, err
		}
		if n, err := s.st.Q.WalletLiveOffersCount(ctx, db.WalletLiveOffersCountParams{ParentID: p.ID, Now: s.now().Unix()}); err != nil {
			return WalletItem{}, err
		} else if n >= MaxOffers {
			return WalletItem{}, invalid(fmt.Sprintf("a card takes at most %d offers", MaxOffers))
		}
	} else if in.ParentID != "" {
		return WalletItem{}, invalid("only offers have a parent")
	}
	if err := s.checkAssets(ctx, c.data); err != nil {
		return WalletItem{}, err
	}
	if err := room(ctx, s.st.Q, in.Kind, 1); err != nil {
		return WalletItem{}, err
	}
	sid := ""
	if in.Secret != nil && *in.Secret != "" {
		if sid, err = s.seal(ctx, c.title, *in.Secret, by); err != nil {
			return WalletItem{}, err
		}
	}
	now := s.now().Unix()
	id := ids.New("wal_")
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.WalletInsert(ctx, c.insert(id, in.Kind, in.ParentID, in.Deadline, now, by, owner, key)); err != nil {
			return err
		}
		if sid == "" {
			return nil
		}
		_, err := q.WalletSetSecret(ctx, db.WalletSetSecretParams{SecretID: sid, UpdatedAt: now, ID: id})
		return err
	})
	if err != nil {
		s.unseal(ctx, sid)
		return WalletItem{}, err
	}
	s.touch()
	s.ensureLook(ctx, id)
	return s.Get(ctx, id)
}

func (s *Service) seal(ctx context.Context, title, value string, by WalletActor) (string, error) {
	sec := s.secretStore()
	if sec == nil {
		return "", ErrUnavailable
	}
	v, ok := cleanSecret(value)
	if !ok {
		return "", ErrInvalid
	}
	sid, err := sec.Put(ctx, "", secrets.Secret{
		Kind: secrets.KindPassword, Name: textcap.Line("Wallet: "+title, 120), Value: v, Private: true,
		By: secrets.Actor{Kind: by.Kind, Name: textcap.Line(by.Name, 120)},
	})
	if err != nil {
		return "", ErrUnavailable
	}
	return sid, nil
}

func (s *Service) unseal(ctx context.Context, sid string) {
	if sec := s.secretStore(); sec != nil && sid != "" {
		_ = sec.Delete(ctx, sid)
	}
}

func toItem(r db.WalletItem) WalletItem {
	it := WalletItem{
		ID: r.ID, Kind: Kind(r.Kind), ParentID: r.ParentID, Title: r.Title, Subtitle: r.Subtitle, App: r.App, Color: r.Color,
		Number: r.Number, CodeFormat: r.CodeFormat, Balance: r.Balance, Unit: r.Unit, Status: r.Status, Deadline: r.Deadline,
		Action: r.Action, HasAction: r.ActionRef != "", StashSlug: r.StashSlug, By: WalletActor{Kind: r.ByKind, Name: r.ByName},
		Profile: int(r.Profile), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Package: r.Package, SourceRef: r.SourceRef,
		HasSecret: r.SecretID != "", Actions: actionNames(r.Actions), ActionRef: r.ActionRef, ActionRefs: actionRefs(r.Actions),
		Key: r.ExtKey, owner: r.ExtOwner, CodeValue: r.CodeValue, BalanceValue: r.BalanceValue, Look: lookOf(r.Look),
	}
	_ = json.Unmarshal([]byte(r.Data), &it.Data)
	return it
}

func (it WalletItem) SeenBy(owner string) WalletItem {
	if it.owner != owner {
		it.Table = nil
	}
	it.Code = nil
	if owner == "" || it.owner != owner {
		it.Key = ""
	}
	return it
}

func WithCode(it WalletItem) WalletItem {
	payload := encoded(it.CodeValue, it.Number)
	it.Code = drawCode(it.CodeFormat, payload)
	if it.Code != nil && len(it.Code.Bars) > 0 && (it.Kind == KindTicket || it.Kind == KindOrder) {
		if q := drawCode(string(barcode.QR), payload); q != nil {
			it.Code.QR = q.Modules
		}
	}
	return it
}

func encoded(codeValue, number string) string {
	if codeValue != "" {
		return codeValue
	}
	return number
}

func withCodes(items []WalletItem) {
	for i := range items {
		items[i] = WithCode(items[i])
	}
}

type WalletCode struct {
	Format  string   `json:"format"`
	Modules []string `json:"modules,omitempty" doc:"Rows of 0 and 1 of a 2D code"`
	Bars    []int    `json:"bars,omitempty" doc:"Widths in modules of a linear code, bar first"`
	QR      []string `json:"qr,omitempty" doc:"A ticket's or order's linear number as a QR code, for faces that draw only 2D codes"`
	Version int      `json:"version,omitempty"`
	ECLevel string   `json:"ecLevel,omitempty"`
}

func drawCode(format, number string) *WalletCode {
	if number == "" {
		return nil
	}
	if format == "none" || format == "" {
		format = string(barcode.QR)
	}
	c, err := barcode.Encode(barcode.Format(format), number, barcode.Options{})
	if err != nil {
		return nil
	}
	return &WalletCode{Format: string(c.Format), Modules: c.Modules, Bars: c.Bars, Version: c.Version, ECLevel: c.ECLevel}
}

// AssetChecker answers which of the images are not stored.
type AssetChecker interface {
	Missing(ctx context.Context, ids []string) ([]string, error)
}

func (s *Service) SetAssets(a AssetChecker) {
	s.mu.Lock()
	s.assets = a
	s.mu.Unlock()
}

func (s *Service) checkAssets(ctx context.Context, all ...WalletData) error {
	s.mu.RLock()
	a := s.assets
	s.mu.RUnlock()
	if a == nil {
		return nil
	}
	seen := map[string]bool{}
	var want []string
	add := func(ref string) {
		if id, ok := assets.ParseRef(ref); ok && !seen[id] {
			seen[id] = true
			want = append(want, id)
		}
	}
	for _, d := range all {
		add(d.Image)
		add(d.Logo)
		for _, c := range d.Categories {
			add(c.Image)
		}
	}
	missing, err := a.Missing(ctx, want)
	if err == nil && len(missing) > 0 {
		err = invalid("the image " + assets.Ref(missing[0]) + " is not stored; save it with assets_save first")
	}
	return err
}

func actionMap(raw string) map[string]string {
	m := map[string]string{}
	_ = json.Unmarshal([]byte(raw), &m)
	return m
}

func actionRefs(raw string) map[string]string {
	out := map[string]string{}
	for name, ref := range actionMap(raw) {
		if slices.Contains(ActionNames, name) {
			out[name] = ref
		}
	}
	return out
}

func actionNames(raw string) []string {
	out := []string{}
	for name := range actionMap(raw) {
		if slices.Contains(ActionNames, name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Service) Get(ctx context.Context, id string) (WalletItem, error) {
	r, err := s.st.Q.WalletGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return WalletItem{}, ErrNotFound
	}
	if err != nil {
		return WalletItem{}, err
	}
	items := []WalletItem{toItem(r)}
	s.markFailing(ctx, items)
	s.markTables(ctx, items)
	return items[0], nil
}

func (s *Service) Update(ctx context.Context, id string, in WalletInput, by WalletActor) (WalletItem, error) {
	r, err := s.row(ctx, id)
	if err != nil {
		return WalletItem{}, err
	}
	if in.Secret != nil && by.Kind != "you" && (r.SecretID != "" || *in.Secret == "") {
		return WalletItem{}, ErrOwnerOnly
	}
	in.Kind = Kind(r.Kind)
	keepRefs(&in, r)
	if toItem(r).Data.TrialKept {
		in.Data.TrialKept = true
	}
	c, err := normalize(in)
	if err != nil {
		return WalletItem{}, err
	}
	if in.Kind == KindOffer && c.data.Category != "" && c.data.Category != toItem(r).Data.Category {
		if p, err := s.row(ctx, r.ParentID); err != nil {
			return WalletItem{}, err
		} else if err := inCategories(p, c.data.Category); err != nil {
			return WalletItem{}, err
		}
	}
	if err := s.checkAssets(ctx, c.data); err != nil {
		return WalletItem{}, err
	}
	sid := r.SecretID
	switch {
	case in.Secret == nil:
	case *in.Secret == "":
		sid = ""
	default:
		if sid, err = s.seal(ctx, c.title, *in.Secret, by); err != nil {
			return WalletItem{}, err
		}
	}
	now := s.now().Unix()
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.WalletUpdate(ctx, c.update(id, in.Deadline, now)); err != nil {
			return err
		}
		if sid == r.SecretID {
			return nil
		}
		_, err := q.WalletSetSecret(ctx, db.WalletSetSecretParams{SecretID: sid, UpdatedAt: now, ID: id})
		return err
	})
	if err != nil {
		if sid != r.SecretID {
			s.unseal(ctx, sid)
		}
		return WalletItem{}, err
	}
	if sid != r.SecretID {
		s.unseal(ctx, r.SecretID)
	}
	s.touch()
	s.ensureLook(ctx, id)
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
	s.touch()
	return nil
}

func (s *Service) Delete(ctx context.Context, id string, by WalletActor) error {
	var sealed []string
	err := s.st.Tx(ctx, func(q *db.Queries) (err error) {
		sealed, err = remove(ctx, q, id, by)
		return err
	})
	if err != nil {
		return err
	}
	s.touch()
	for _, sid := range sealed {
		s.unseal(ctx, sid)
	}
	return nil
}

// remove deletes an item with its offers and answers the sealed codes that go with them.
func remove(ctx context.Context, q *db.Queries, id string, by WalletActor) ([]string, error) {
	sealed, err := q.WalletSecretIDs(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(sealed) > 0 && by.Kind != "you" {
		if _, err := rowOf(ctx, q, id); err != nil {
			return nil, err
		}
		return nil, ErrOwnerOnly
	}
	n, err := q.WalletDelete(ctx, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	return sealed, q.WalletDeleteChildren(ctx, id)
}

type WalletListResult struct {
	Items []WalletItem `json:"items"`
	Next  string       `json:"next,omitempty"`
}

func (s *Service) List(ctx context.Context, kind Kind, parent, cursor string, limit int, live bool) (WalletListResult, error) {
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
	alive := int64(0)
	if live {
		alive = 1
	}
	now := s.now().Unix()
	var rows []db.WalletItem
	var err error
	if parent == "" {
		rows, err = s.st.Q.WalletList(ctx, db.WalletListParams{Kind: string(kind), Live: alive, Now: now, BeforeAt: c.At, BeforeID: c.ID, Lim: int64(lim) + 1})
	} else {
		rows, err = s.st.Q.WalletListOf(ctx, db.WalletListOfParams{Kind: string(kind), ParentID: parent, Live: alive, Now: now, BeforeAt: c.At, BeforeID: c.ID, Lim: int64(lim) + 1})
	}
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
	s.markFailing(ctx, res.Items)
	s.markPaused(ctx, res.Items)
	s.markTables(ctx, res.Items)
	return res, nil
}

type WalletSummary struct {
	Counts map[string]int `json:"counts"`
	Total  int            `json:"total"`
	Needs  []WalletItem   `json:"needs"`
}

func (s *Service) Summary(ctx context.Context) (WalletSummary, error) {
	out := WalletSummary{Counts: map[string]int{}, Needs: []WalletItem{}}
	counts, err := s.st.Q.WalletKindCounts(ctx, s.now().Unix())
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
		if !s.isPaused(ctx, r.ByKind, r.ExtOwner, r.Package) {
			out.Needs = append(out.Needs, toItem(r))
		}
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
	defer s.touch()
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

func (s *Service) row(ctx context.Context, id string) (db.WalletItem, error) {
	return rowOf(ctx, s.st.Q, id)
}

func (s *Service) RunAction(ctx context.Context, id, action string) error {
	r, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	if action == LocalKeepTrial {
		return s.keepTrial(ctx, r)
	}
	if s.isPaused(ctx, r.ByKind, r.ExtOwner, r.Package) {
		return ErrPaused
	}
	ref := r.ActionRef
	if action != "" {
		ref = actionMap(r.Actions)[action]
		if !slices.Contains(ActionNames, action) {
			ref = ""
		}
	}
	if ref == "" {
		return ErrInvalid
	}
	s.mu.RLock()
	run := s.runner
	s.mu.RUnlock()
	if run == nil {
		return ErrUnavailable
	}
	key := r.ID + "\x00" + action
	if err := s.start(key); err != nil {
		return err
	}
	if err := run.Run(ctx, ActRequest{Ref: ref, Item: r.ID, Action: action}); err != nil {
		s.mu.Lock()
		delete(s.started, key)
		s.mu.Unlock()
		if errors.Is(err, ErrNotApproved) || errors.Is(err, ErrPaused) {
			return err
		}
		return ErrUnavailable
	}
	return nil
}

func (s *Service) start(key string) error {
	now := s.now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.started[key]; ok && now-at < int64(actWindow/time.Second) {
		return ErrBusy
	}
	if len(s.started) >= maxStarted {
		for k, at := range s.started {
			if now-at >= int64(actWindow/time.Second) {
				delete(s.started, k)
			}
		}
		if len(s.started) >= maxStarted {
			return ErrBusy
		}
	}
	s.started[key] = now
	return nil
}

func (s *Service) keepTrial(ctx context.Context, r db.WalletItem) error {
	it := toItem(r)
	if it.Kind != KindSubscription || !it.Data.Trial {
		return ErrInvalid
	}
	it.Data.TrialKept = true
	_, err := s.st.Q.WalletSetLocal(ctx, db.WalletSetLocalParams{Data: jsonOf(it.Data), Action: "", UpdatedAt: s.now().Unix(), ID: r.ID})
	s.touch()
	return err
}

func (s *Service) Open(ctx context.Context, id string) error {
	r, err := s.row(ctx, id)
	if err != nil {
		return err
	}
	if r.Package == "" || !deviceapi.ValidProfileUser(int(r.Profile)) {
		return ErrInvalid
	}
	s.mu.RLock()
	l := s.launcher
	s.mu.RUnlock()
	if l == nil {
		return ErrUnavailable
	}
	if err := l.LaunchApp(ctx, r.Package, int(r.Profile)); err != nil {
		return ErrUnavailable
	}
	return nil
}

func MoneyLike(k Kind) bool { return k == KindGiftcard || k == KindCard || k == KindPass }

func (s *Service) Reveal(ctx context.Context, id string) (string, error) {
	r, err := s.row(ctx, id)
	if err != nil {
		return "", err
	}
	if r.SecretID == "" {
		return "", ErrNotFound
	}
	sec := s.secretStore()
	if sec == nil {
		return "", ErrUnavailable
	}
	v, err := sec.Value(ctx, r.SecretID, "wallet")
	if errors.Is(err, secrets.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", ErrUnavailable
	}
	return v, nil
}

type WalletParcel struct {
	ItemID   string   `json:"itemId"`
	Title    string   `json:"title"`
	Carrier  string   `json:"carrier,omitempty"`
	Tracking string   `json:"tracking,omitempty"`
	Steps    []string `json:"steps"`
	Step     int      `json:"step"`
	Status   string   `json:"status" enum:"moving,delivered,problem"`
	Eta      int64    `json:"eta,omitempty"`
}

func (s *Service) ParcelBySource(ctx context.Context, ref string) (WalletParcel, error) {
	if !sourceRe.MatchString(ref) {
		return WalletParcel{}, ErrInvalid
	}
	r, err := s.st.Q.WalletBySource(ctx, ref)
	if errors.Is(err, sql.ErrNoRows) {
		return WalletParcel{}, ErrNotFound
	}
	if err != nil {
		return WalletParcel{}, err
	}
	it := toItem(r)
	if it.Data.Tracking == "" && len(it.Data.Steps) == 0 {
		return WalletParcel{}, ErrNotFound
	}
	p := WalletParcel{
		ItemID: it.ID, Title: it.Title, Carrier: it.Data.Carrier, Tracking: it.Data.Tracking, Steps: it.Data.Steps, Step: it.Data.Step,
		Status: "moving", Eta: it.Deadline,
	}
	if p.Steps == nil {
		p.Steps = []string{}
	}
	switch it.Status {
	case "done":
		p.Status = "delivered"
	case "expired":
		p.Status = "problem"
	}
	return p, nil
}

// OwnerCount counts the items an owner key keeps and how many of them hold a sealed secret.
func (s *Service) OwnerCount(ctx context.Context, owner string) (items, sealed int, err error) {
	rows, err := s.st.Q.WalletByOwner(ctx, owner)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range rows {
		if r.SecretID != "" {
			sealed++
		}
	}
	return len(rows), sealed, nil
}

// DeleteOwner deletes every item an owner key keeps, with their offers, as the owner would one by
// one, so sealed secrets leave the Stash after the commit.
func (s *Service) DeleteOwner(ctx context.Context, owner string) error {
	rows, err := s.st.Q.WalletByOwner(ctx, owner)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.Delete(ctx, r.ID, WalletActor{Kind: "you"}); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

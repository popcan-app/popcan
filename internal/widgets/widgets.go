package widgets

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrInvalid   = errors.New("widgets: invalid widget")
	ErrNotFound  = errors.New("widgets: not found")
	ErrForbidden = errors.New("widgets: owned by someone else")
	ErrTooMany   = errors.New("widgets: too many widgets")
)

const (
	MaxBlocksBytes = 64 << 10
	MaxBlocks      = 8
	MaxItems       = 20
	MaxValues      = 200
	MaxTotal       = 200
	MaxPerOwner    = 20
)

var (
	Accents = []string{"primary", "brand", "agent", "ok", "warn", "danger"}
	Tones   = []string{"plain", "tint", "solid"}
	Sizes   = []string{"s", "m", "l", "w"}
	Icons   = []string{"", "star", "package", "bell", "camera", "cart", "chart", "clock", "calendar", "wallet", "sparkles", "code", "smartphone", "globe", "mail", "heart", "play", "zap"}
	kinds   = []string{"stat", "chart", "list", "text", "progress", "shortcuts", "gallery", "cta"}
	charts  = []string{"line", "spark", "bar"}
	status  = []string{"", "ok", "warn", "off", "danger", "busy"}
)

type Item struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Detail      string `json:"detail,omitempty"`
	Value       string `json:"value,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusLabel string `json:"statusLabel,omitempty"`
}

type Shortcut struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Icon   string `json:"icon,omitempty"`
	Accent string `json:"accent,omitempty"`
	Run    string `json:"run"`
}

type Shot struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Failed bool   `json:"failed,omitempty"`
	Run    string `json:"run,omitempty"`
}

type Block struct {
	Kind      string     `json:"kind" enum:"stat,chart,list,text,progress,shortcuts,gallery,cta"`
	Value     string     `json:"value,omitempty"`
	Unit      string     `json:"unit,omitempty"`
	Delta     string     `json:"delta,omitempty"`
	Caption   string     `json:"caption,omitempty"`
	Chart     string     `json:"chart,omitempty"`
	Values    []float64  `json:"values,omitempty"`
	Labels    []string   `json:"labels,omitempty"`
	Items     []Item     `json:"items,omitempty"`
	Text      string     `json:"text,omitempty"`
	Current   float64    `json:"current,omitempty"`
	Max       float64    `json:"max,omitempty"`
	Label     string     `json:"label,omitempty"`
	Shortcuts []Shortcut `json:"shortcuts,omitempty"`
	Shots     []Shot     `json:"shots,omitempty"`
	Action    string     `json:"action,omitempty"`
	Run       string     `json:"run,omitempty"`
}

type Definition struct {
	Title  string  `json:"title"`
	Icon   string  `json:"icon,omitempty"`
	Accent string  `json:"accent,omitempty"`
	Blocks []Block `json:"blocks"`
}

type Widget struct {
	ID        string  `json:"id"`
	Owner     string  `json:"owner"`
	Title     string  `json:"title"`
	Icon      string  `json:"icon"`
	Accent    string  `json:"accent" enum:"primary,brand,agent,ok,warn,danger"`
	Blocks    []Block `json:"blocks"`
	Size      string  `json:"size" enum:"s,m,l,w"`
	Tone      string  `json:"tone" enum:"plain,tint,solid"`
	Position  int64   `json:"position"`
	Hidden    bool    `json:"hidden"`
	CreatedAt int64   `json:"createdAt"`
	UpdatedAt int64   `json:"updatedAt"`
}

func text(s string, n int) bool {
	if utf8.RuneCountInString(s) > n || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 && r != '\n' {
			return false
		}
	}
	return true
}

func ValidID(id string) bool {
	if id == "" || len(id) > 48 || id[0] == '-' {
		return false
	}
	return strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

func (b Block) valid() bool {
	if !slices.Contains(kinds, b.Kind) {
		return false
	}
	for _, s := range []string{b.Value, b.Unit, b.Delta, b.Caption, b.Label} {
		if !text(s, 120) {
			return false
		}
	}
	if !text(b.Text, 2000) || len(b.Values) > MaxValues || len(b.Labels) > MaxValues || len(b.Items) > MaxItems {
		return false
	}
	if b.Chart != "" && !slices.Contains(charts, b.Chart) {
		return false
	}
	for _, v := range append(slices.Clone(b.Values), b.Current, b.Max) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	for _, l := range b.Labels {
		if !text(l, 40) {
			return false
		}
	}
	for _, it := range b.Items {
		if !text(it.ID, 40) || it.ID == "" || !text(it.Title, 120) || !text(it.Detail, 200) || !text(it.Value, 60) || !text(it.StatusLabel, 40) || !slices.Contains(status, it.Status) {
			return false
		}
	}
	if len(b.Shortcuts) > MaxItems || len(b.Shots) > MaxItems || !text(b.Action, 40) || (b.Run != "" && !home.ValidRef(b.Run)) {
		return false
	}
	for _, sc := range b.Shortcuts {
		if !text(sc.ID, 40) || sc.ID == "" || !text(sc.Label, 40) || sc.Label == "" || !home.ValidRef(sc.Run) ||
			(sc.Icon != "" && !slices.Contains(home.Icons(), sc.Icon)) || (sc.Accent != "" && !slices.Contains(Accents, sc.Accent)) {
			return false
		}
	}
	for _, sh := range b.Shots {
		if !text(sh.ID, 40) || sh.ID == "" || !text(sh.Label, 120) || sh.Label == "" || (sh.Run != "" && !home.ValidRun(sh.Run)) {
			return false
		}
	}
	if b.Kind == "cta" && (b.Run == "" || strings.TrimSpace(b.Action) == "") {
		return false
	}
	return true
}

func (b Block) refs() []string {
	out := []string{}
	if b.Run != "" {
		out = append(out, b.Run)
	}
	for _, sc := range b.Shortcuts {
		out = append(out, sc.Run)
	}
	return out
}

func ownRefs(owner string, blocks []Block) error {
	slug, ok := strings.CutPrefix(owner, "skill:")
	if !ok {
		return nil
	}
	for _, b := range blocks {
		for _, r := range b.refs() {
			if !strings.HasPrefix(r, slug+"#") {
				return fmt.Errorf("%w: a skill's widget runs only its own functions", ErrInvalid)
			}
		}
	}
	return nil
}

func ParseBlocks(raw []byte) ([]Block, error) {
	if len(raw) > MaxBlocksBytes {
		return nil, fmt.Errorf("%w: too large", ErrInvalid)
	}
	var blocks []Block
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&blocks); err != nil {
		return nil, fmt.Errorf("%w: blocks", ErrInvalid)
	}
	if err := ValidateBlocks(blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

func ValidateBlocks(blocks []Block) error {
	if len(blocks) > MaxBlocks {
		return fmt.Errorf("%w: too many blocks", ErrInvalid)
	}
	for _, b := range blocks {
		if !b.valid() {
			return fmt.Errorf("%w: block", ErrInvalid)
		}
	}
	return nil
}

func (d Definition) Validate() error {
	if strings.TrimSpace(d.Title) == "" || !text(d.Title, 80) || !slices.Contains(Icons, d.Icon) || (d.Accent != "" && !slices.Contains(Accents, d.Accent)) {
		return ErrInvalid
	}
	return ValidateBlocks(d.Blocks)
}

type Service struct {
	q      *db.Queries
	now    func() time.Time
	health Health
}

// Health tells which refs failed on their last run.
type Health func(ctx context.Context, refs []string) map[string]bool

func (s *Service) SetHealth(h Health) { s.health = h }

func New(q *db.Queries, now func() time.Time) *Service { return &Service{q: q, now: now} }

func encode(blocks []Block) (string, error) {
	if blocks == nil {
		blocks = []Block{}
	}
	b, err := json.Marshal(blocks)
	if err != nil || len(b) > MaxBlocksBytes {
		return "", fmt.Errorf("%w: too large", ErrInvalid)
	}
	return string(b), nil
}

func (s *Service) Define(ctx context.Context, owner, id string, def Definition) (Widget, error) {
	if !ValidID(id) || owner == "" {
		return Widget{}, ErrInvalid
	}
	if err := def.Validate(); err != nil {
		return Widget{}, err
	}
	if err := ownRefs(owner, def.Blocks); err != nil {
		return Widget{}, err
	}
	if def.Accent == "" {
		def.Accent = "primary"
	}
	blocks, err := encode(def.Blocks)
	if err != nil {
		return Widget{}, err
	}
	now := s.now().Unix()
	cur, err := s.q.GetWidget(ctx, id)
	switch {
	case err == nil:
		if cur.Owner != owner {
			return Widget{}, ErrForbidden
		}
		if err := s.q.UpdateWidgetDefinition(ctx, db.UpdateWidgetDefinitionParams{Title: def.Title, Icon: def.Icon, Accent: def.Accent, Blocks: blocks, UpdatedAt: now, ID: id, Owner: owner}); err != nil {
			return Widget{}, err
		}
	case errors.Is(err, sql.ErrNoRows):
		total, err := s.q.CountWidgets(ctx)
		if err != nil {
			return Widget{}, err
		}
		mine, err := s.q.CountWidgetsByOwner(ctx, owner)
		if err != nil {
			return Widget{}, err
		}
		if total >= MaxTotal || mine >= MaxPerOwner {
			return Widget{}, ErrTooMany
		}
		if err := s.q.InsertWidget(ctx, db.InsertWidgetParams{ID: id, Owner: owner, Title: def.Title, Icon: def.Icon, Accent: def.Accent, Blocks: blocks, Position: total, CreatedAt: now, UpdatedAt: now}); err != nil {
			return Widget{}, err
		}
	default:
		return Widget{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, owner, id string, blocks []Block) (Widget, error) {
	if err := ValidateBlocks(blocks); err != nil {
		return Widget{}, err
	}
	if err := ownRefs(owner, blocks); err != nil {
		return Widget{}, err
	}
	cur, err := s.q.GetWidget(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Widget{}, ErrNotFound
	}
	if err != nil {
		return Widget{}, err
	}
	if cur.Owner != owner {
		return Widget{}, ErrForbidden
	}
	enc, err := encode(blocks)
	if err != nil {
		return Widget{}, err
	}
	if err := s.q.UpdateWidgetBlocks(ctx, db.UpdateWidgetBlocksParams{Blocks: enc, UpdatedAt: s.now().Unix(), ID: id, Owner: owner}); err != nil {
		return Widget{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Remove(ctx context.Context, owner, id string) error {
	cur, err := s.q.GetWidget(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if owner != "" && cur.Owner != owner {
		return ErrForbidden
	}
	return s.q.DeleteWidget(ctx, id)
}

func (s *Service) Get(ctx context.Context, id string) (Widget, error) {
	w, err := s.q.GetWidget(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Widget{}, ErrNotFound
	}
	if err != nil {
		return Widget{}, err
	}
	return fromRow(w), nil
}

func fromRow(w db.Widget) Widget {
	var blocks []Block
	if json.Unmarshal([]byte(w.Blocks), &blocks) != nil || blocks == nil {
		blocks = []Block{}
	}
	return Widget{ID: w.ID, Owner: w.Owner, Title: w.Title, Icon: w.Icon, Accent: w.Accent, Blocks: blocks, Size: w.Size, Tone: w.Tone, Position: w.Position, Hidden: w.Hidden != 0, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
}

func (s *Service) List(ctx context.Context, owner string) ([]Widget, error) {
	var rows []db.Widget
	var err error
	if owner == "" {
		rows, err = s.q.ListWidgets(ctx)
	} else {
		rows, err = s.q.ListWidgetsByOwner(ctx, owner)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Widget, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

type Layout struct {
	Size     string `json:"size" enum:"s,m,l,w"`
	Tone     string `json:"tone" enum:"plain,tint,solid"`
	Position int64  `json:"position" minimum:"0" maximum:"10000"`
	Hidden   bool   `json:"hidden"`
}

func (s *Service) SetLayout(ctx context.Context, id string, l Layout) (Widget, error) {
	if !slices.Contains(Sizes, l.Size) || !slices.Contains(Tones, l.Tone) || l.Position < 0 || l.Position > 10000 {
		return Widget{}, ErrInvalid
	}
	if _, err := s.Get(ctx, id); err != nil {
		return Widget{}, err
	}
	hidden := int64(0)
	if l.Hidden {
		hidden = 1
	}
	if err := s.q.UpdateWidgetLayout(ctx, db.UpdateWidgetLayoutParams{Size: l.Size, Tone: l.Tone, Position: l.Position, Hidden: hidden, ID: id}); err != nil {
		return Widget{}, err
	}
	return s.Get(ctx, id)
}

package widgets

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

var (
	ErrInvalid   = widgetdef.ErrInvalid
	ErrNotFound  = errors.New("widgets: not found")
	ErrForbidden = errors.New("widgets: owned by someone else")
	ErrTooMany   = errors.New("widgets: too many widgets")
)

const (
	MaxTitle    = 80
	MaxTotal    = 200
	MaxPerOwner = 20
)

var (
	Tones = widgetdef.Tones
	Sizes = widgetdef.Sizes
)

type Definition struct {
	Version    int              `json:"version,omitempty" minimum:"0" maximum:"1" doc:"1 when given: the label kit's widget schema version"`
	Title      string           `json:"title" maxLength:"80"`
	Icon       string           `json:"icon,omitempty"`
	Accent     string           `json:"accent,omitempty"`
	Tone       string           `json:"tone,omitempty" doc:"The first tone; the owner's layout decides afterwards"`
	Size       string           `json:"size,omitempty" doc:"The first size; the owner's layout decides afterwards"`
	HideHeader bool             `json:"hideHeader,omitempty"`
	Flush      bool             `json:"flush,omitempty"`
	Mono       bool             `json:"mono,omitempty"`
	Blocks     widgetdef.Blocks `json:"blocks"`
}

type Widget struct {
	ID         string           `json:"id"`
	Owner      string           `json:"owner"`
	Title      string           `json:"title"`
	Icon       string           `json:"icon"`
	Accent     string           `json:"accent" enum:"primary,brand,agent,ok,warn,danger"`
	HideHeader bool             `json:"hideHeader,omitempty"`
	Flush      bool             `json:"flush,omitempty"`
	Mono       bool             `json:"mono,omitempty"`
	Blocks     widgetdef.Blocks `json:"blocks"`
	Size       string           `json:"size" enum:"s,m,l,w"`
	Tone       string           `json:"tone" enum:"plain,tint,solid"`
	Position   int64            `json:"position"`
	Hidden     bool             `json:"hidden"`
	CreatedAt  int64            `json:"createdAt"`
	UpdatedAt  int64            `json:"updatedAt"`
}

func ValidID(id string) bool {
	if id == "" || len(id) > 48 || id[0] == '-' {
		return false
	}
	return strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

func invalid(path, code string) error { return &widgetdef.Error{Path: path, Code: code} }

func (d *Definition) normalize() error {
	if d.Version != 0 && d.Version != widgetdef.Version {
		return invalid("version", "version")
	}
	if d.Icon != "" {
		icon := widgetdef.LegacyIcon(d.Icon, "")
		if icon == "" {
			return invalid("icon", "enum")
		}
		d.Icon = icon
	}
	if utf8.RuneCountInString(d.Title) > MaxTitle {
		return invalid("title", "too_long")
	}
	widgetdef.Titled(d.Blocks, d.Title)
	return nil
}

func (d Definition) widget(id string) widgetdef.WidgetDefinition {
	return widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: id, Title: d.Title, Icon: d.Icon, Accent: d.Accent, Tone: d.Tone, Size: d.Size, HideHeader: d.HideHeader, Flush: d.Flush, Mono: d.Mono, Blocks: d.Blocks}
}

// Validate checks a definition as Define does, without the asset and ownership checks.
func (d Definition) Validate() error {
	if err := d.normalize(); err != nil {
		return err
	}
	w := d.widget("w")
	if err := widgetdef.Check(&w, widgetdef.Stored); err != nil {
		return err
	}
	return widgetdef.CheckCodes(d.Blocks)
}

func ValidateBlocks(blocks widgetdef.Blocks) error {
	if err := widgetdef.CheckBlocks(blocks); err != nil {
		return err
	}
	return widgetdef.CheckCodes(blocks)
}

func ownRefs(owner string, blocks widgetdef.Blocks) error {
	slug, ok := strings.CutPrefix(owner, "skill:")
	if !ok {
		return nil
	}
	for _, a := range widgetdef.Actions(blocks) {
		if !widgetdef.ValidRun(a) && !strings.HasPrefix(a, slug+"#") {
			return fmt.Errorf("%w: a skill's widget runs only its own functions", ErrInvalid)
		}
	}
	return nil
}

type Service struct {
	mu     sync.Mutex
	views  map[string]cachedView
	gen    int
	q      *db.Queries
	now    func() time.Time
	health Health
	assets AssetCheck
	makers Makers
	paused func(ctx context.Context, slug string) bool
}

// Makers names the maker of a widget from its owner key (agent:builtin, token:<id>, skill:<slug>) for the panel.
type Makers func(ctx context.Context, owner string) string

func (s *Service) SetMakers(m Makers) { s.makers = m }

func (s *Service) maker(ctx context.Context, owner string) string {
	if s.makers != nil {
		return s.makers(ctx, owner)
	}
	return MakerName(owner)
}

// MakerName is a maker's name without lookups: a skill's slug, nothing for other owner keys.
func MakerName(owner string) string {
	slug, ok := strings.CutPrefix(owner, "skill:")
	if !ok {
		return ""
	}
	return slug
}

// Health tells which refs failed on their last run.
type Health func(ctx context.Context, refs []string) map[string]bool

// AssetCheck tells whether a stored image exists.
type AssetCheck func(ctx context.Context, id string) bool

func (s *Service) SetHealth(h Health) { s.health = h }

// SetPaused tells which skills are paused: their widgets leave the home panel and actions that
// call them are shown off.
func (s *Service) SetPaused(p func(ctx context.Context, slug string) bool) { s.paused = p }

func (s *Service) SetAssets(a AssetCheck) { s.assets = a }

func New(q *db.Queries, now func() time.Time) *Service { return &Service{q: q, now: now} }

func encode(blocks widgetdef.Blocks) (string, error) {
	if blocks == nil {
		blocks = widgetdef.Blocks{}
	}
	b, err := json.Marshal(blocks)
	if err != nil || len(b) > widgetdef.MaxBytes {
		return "", invalid("blocks", "too_long")
	}
	return string(b), nil
}

func (s *Service) checkBlocks(ctx context.Context, owner string, blocks widgetdef.Blocks) error {
	if err := widgetdef.CheckCodes(blocks); err != nil {
		return err
	}
	if err := ownRefs(owner, blocks); err != nil {
		return err
	}
	if s.assets != nil {
		for _, id := range widgetdef.Assets(blocks) {
			if !s.assets(ctx, id) {
				return fmt.Errorf("%w: image asset:%s is not stored; save it with assets_save first", ErrInvalid, id)
			}
		}
	}
	return nil
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// prepared is a definition that passed every check of a save.
type prepared struct {
	def    Definition
	blocks string
	// cur is the widget the save replaces, nil for a new one, which goes to position.
	cur      *db.Widget
	position int64
}

// prepare is everything Define does before it writes, so a preview refuses exactly what a save would.
func (s *Service) prepare(ctx context.Context, owner, id string, def Definition) (prepared, error) {
	if !ValidID(id) {
		return prepared{}, invalid("id", "invalid")
	}
	if owner == "" {
		return prepared{}, ErrInvalid
	}
	if err := def.normalize(); err != nil {
		return prepared{}, err
	}
	w := def.widget(id)
	if err := widgetdef.Check(&w, widgetdef.Stored); err != nil {
		return prepared{}, err
	}
	if err := s.checkBlocks(ctx, owner, def.Blocks); err != nil {
		return prepared{}, err
	}
	def.Accent = cmp.Or(def.Accent, "primary")
	def.Size, def.Tone = cmp.Or(def.Size, "s"), cmp.Or(def.Tone, "plain")
	blocks, err := encode(def.Blocks)
	if err != nil {
		return prepared{}, err
	}
	p := prepared{def: def, blocks: blocks}
	cur, err := s.q.GetWidget(ctx, id)
	if err == nil {
		if cur.Owner != owner {
			return prepared{}, ErrForbidden
		}
		p.cur = &cur
		return p, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return prepared{}, err
	}
	if p.position, err = s.q.CountWidgets(ctx); err != nil {
		return prepared{}, err
	}
	mine, err := s.q.CountWidgetsByOwner(ctx, owner)
	if err != nil {
		return prepared{}, err
	}
	if p.position >= MaxTotal || mine >= MaxPerOwner {
		return prepared{}, ErrTooMany
	}
	return p, nil
}

// Preview is a draft as a save would store and show it.
type Preview struct {
	ID       string                     `json:"id"`
	Draft    Definition                 `json:"draft"`
	View     widgetdef.WidgetDefinition `json:"view"`
	Replaces bool                       `json:"replaces"`
}

// Preview checks and draws a draft like Define and stores nothing.
func (s *Service) Preview(ctx context.Context, owner, id string, def Definition) (Preview, error) {
	p, err := s.prepare(ctx, owner, id, def)
	if err != nil {
		return Preview{}, err
	}
	p.def.Version = widgetdef.Version
	shown := p.def.widget(id)
	if p.cur != nil {
		shown.Size, shown.Tone = p.cur.Size, p.cur.Tone
	}
	view, err := widgetdef.Render(shown)
	if err != nil {
		return Preview{}, err
	}
	return Preview{ID: id, Draft: p.def, View: view, Replaces: p.cur != nil}, nil
}

func (s *Service) Define(ctx context.Context, owner, id string, def Definition) (Widget, error) {
	p, err := s.prepare(ctx, owner, id, def)
	if err != nil {
		return Widget{}, err
	}
	def = p.def
	now := s.now().Unix()
	defer s.forget(id)
	if p.cur != nil {
		if err := s.q.UpdateWidgetDefinition(ctx, db.UpdateWidgetDefinitionParams{Title: def.Title, Icon: def.Icon, Accent: def.Accent, HideHeader: flag(def.HideHeader), Flush: flag(def.Flush), Mono: flag(def.Mono), Blocks: p.blocks, UpdatedAt: now, ID: id, Owner: owner}); err != nil {
			return Widget{}, err
		}
	} else if err := s.q.InsertWidget(ctx, db.InsertWidgetParams{ID: id, Owner: owner, Title: def.Title, Icon: def.Icon, Accent: def.Accent, HideHeader: flag(def.HideHeader), Flush: flag(def.Flush), Mono: flag(def.Mono), Blocks: p.blocks, Size: def.Size, Tone: def.Tone, Position: p.position, CreatedAt: now, UpdatedAt: now}); err != nil {
		return Widget{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, owner, id string, blocks widgetdef.Blocks) (Widget, error) {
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
	widgetdef.Titled(blocks, cur.Title)
	if err := widgetdef.CheckBlocks(blocks); err != nil {
		return Widget{}, err
	}
	if err := s.checkBlocks(ctx, owner, blocks); err != nil {
		return Widget{}, err
	}
	enc, err := encode(blocks)
	if err != nil {
		return Widget{}, err
	}
	defer s.forget(id)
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
	s.forget(id)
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
	var blocks widgetdef.Blocks
	if json.Unmarshal([]byte(w.Blocks), &blocks) != nil || blocks == nil {
		blocks = widgetdef.Blocks{}
	}
	widgetdef.Titled(blocks, w.Title)
	return Widget{
		ID: w.ID, Owner: w.Owner, Title: w.Title, Icon: widgetdef.LegacyIcon(w.Icon, ""), Accent: w.Accent,
		HideHeader: w.HideHeader != 0, Flush: w.Flush != 0, Mono: w.Mono != 0, Blocks: blocks,
		Size: w.Size, Tone: w.Tone, Position: w.Position, Hidden: w.Hidden != 0, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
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

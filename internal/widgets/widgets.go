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

	"github.com/popcan-app/popcan/internal/bell"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgetimage"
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
	Face       *widgetdef.Face  `json:"face,omitempty"`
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
	Face       *widgetdef.Face  `json:"face,omitempty"`
	Blocks     widgetdef.Blocks `json:"blocks"`
	Size       string           `json:"size" enum:"s,m,l,w"`
	Tone       string           `json:"tone" enum:"plain,tint,solid"`
	Position   int64            `json:"position"`
	Hidden     bool             `json:"hidden"`
	CreatedAt  int64            `json:"createdAt"`
	UpdatedAt  int64            `json:"updatedAt"`
	Rev        int64            `json:"rev" doc:"Grows with every tap and save"`
	Sizes      []string         `json:"sizes,omitempty" enum:"s,m,l,w" doc:"The sizes the widget can have, when a view of a skill draws it"`
	ViewError  string           `json:"viewError,omitempty" doc:"Why the widget is older than its data: its view failed"`
	Answers    []WidgetAnswer   `json:"answers,omitempty" doc:"What the owner answered through blocks whose action is answer, newest last"`
	state      state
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
	d.Face = widgetdef.EnsureFace(d.Face, d.Blocks)
	widgetdef.Titled(d.Blocks, d.Title)
	return nil
}

func (d Definition) widget(id string) widgetdef.WidgetDefinition {
	return widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: id, Title: d.Title, Icon: d.Icon, Accent: d.Accent, Tone: d.Tone, Size: d.Size, HideHeader: d.HideHeader, Flush: d.Flush, Mono: d.Mono, Face: d.Face, Blocks: d.Blocks}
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
	return widgetdef.CheckCodes(d.Face, d.Blocks)
}

// Stored is the definition as it is kept, after the checks of Validate.
func (d Definition) Stored(id string) (widgetdef.WidgetDefinition, error) {
	if err := d.Validate(); err != nil {
		return widgetdef.WidgetDefinition{}, err
	}
	if err := d.normalize(); err != nil {
		return widgetdef.WidgetDefinition{}, err
	}
	return d.widget(id), nil
}

// View is the definition as the panel would show it, after the checks of Validate.
func (d Definition) View() (widgetdef.WidgetDefinition, error) {
	if err := d.Validate(); err != nil {
		return widgetdef.WidgetDefinition{}, err
	}
	if err := d.normalize(); err != nil {
		return widgetdef.WidgetDefinition{}, err
	}
	return widgetdef.RenderWith(d.widget("w"), nil)
}

// ValidateBlocks checks what Update takes, without knowing the widget it goes to.
func ValidateBlocks(face *widgetdef.Face, blocks widgetdef.Blocks) error {
	if face != nil {
		return Definition{Title: "Widget", Face: face, Blocks: blocks}.Validate()
	}
	if err := widgetdef.CheckBlocks(blocks); err != nil {
		return err
	}
	return widgetdef.CheckCodes(nil, blocks)
}

func ownRefs(owner string, face *widgetdef.Face, blocks widgetdef.Blocks) error {
	slug, ok := strings.CutPrefix(owner, "skill:")
	if !ok {
		return nil
	}
	for _, a := range widgetdef.Actions(face, blocks) {
		if l, err := widgetdef.ParseLink(a); err == nil {
			if l.IsPage() && l.Module != slug {
				return fmt.Errorf("%w: a skill's widget opens only its own pages", ErrInvalid)
			}
			continue
		}
		if a == widgetdef.ActionAnswer || widgetdef.ValidRun(a) || widgetdef.IsState(a) {
			continue
		}
		if !strings.HasPrefix(a, slug+"#") {
			return fmt.Errorf("%w: a skill's widget runs only its own functions", ErrInvalid)
		}
	}
	return nil
}

// Glass measures a stored photo for the glass over it.
type Glass func(ctx context.Context, id string) (widgetdef.PhotoTones, bool)

// SetGlass gives the widgets the measured tones and the blurred copy of their photos.
func (s *Service) SetGlass(g Glass) { s.glass = g }

func (s *Service) look(ctx context.Context) widgetdef.Look {
	if s.glass == nil {
		return nil
	}
	return func(id string) (widgetdef.PhotoTones, bool) { return s.glass(ctx, id) }
}

// Look is the glass of photos for a page that shows widgets.
func (s *Service) Look(ctx context.Context) widgetdef.Look { return s.look(ctx) }

// SetSeen is told which widgets drawn by a view someone has before them.
func (s *Service) SetSeen(f func(slug, id string)) { s.seen = f }

// SetRedraw is told which skill's views have to be drawn again because the owner changed a value one of them keeps.
func (s *Service) SetRedraw(f func(slug string)) { s.redraw = f }

// SetDrawable tells whether the view that draws a widget can be drawn as its code is now, ErrNotApproved or ErrNoFunction
// when not. Without it no change of a kept value is refused for that.
func (s *Service) SetDrawable(f func(ctx context.Context, slug, id string) error) { s.drawable = f }

func (w Widget) withoutSecrets() Widget {
	w.Blocks = widgetdef.WithoutSecrets(w.Blocks)
	return w
}

type Service struct {
	links  Links
	writes sync.Mutex // one change of widgets and taps at a time
	gone   map[string]int64
	bell   bell.Bell
	tx     Tx
	runner Runner
	pay    Payments
	mu     sync.Mutex
	views  map[string]cachedView
	gen    int
	q      *db.Queries
	now    func() time.Time
	health Health
	assets AssetCheck
	glass  Glass
	makers Makers
	seen   func(slug, id string)
	paused func(ctx context.Context, slug string) bool
	redraw func(slug string)

	pictures *widgetimage.Renderer
	keys     Keys
	pace     pace

	drawable func(ctx context.Context, slug, id string) error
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

// Links checks that a link to a page names one its skill declares, with params the page takes.
type Links func(ctx context.Context, l widgetdef.Link) error

// SetLinks makes links to pages that no skill declares, or with params a page does not take, refused when saved.
func (s *Service) SetLinks(l Links) { s.links = l }

func (s *Service) checkLinks(ctx context.Context, face *widgetdef.Face, blocks widgetdef.Blocks) error {
	if s.links == nil {
		return nil
	}
	for _, a := range widgetdef.Actions(face, blocks) {
		l, err := widgetdef.ParseLink(a)
		if err != nil || !l.IsPage() {
			continue
		}
		if err := s.links(ctx, l); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	return nil
}

func New(q *db.Queries, now func() time.Time) *Service {
	return &Service{q: q, now: now, gone: map[string]int64{}, tx: func(_ context.Context, fn func(*db.Queries) error) error { return fn(q) }}
}

// Tx runs statements as one.
type Tx func(ctx context.Context, fn func(*db.Queries) error) error

func (s *Service) SetTx(tx Tx) { s.tx = tx }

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

func encodeFace(face *widgetdef.Face) (string, error) {
	if face == nil {
		return "", nil
	}
	b, err := json.Marshal(face)
	if err != nil || len(b) > widgetdef.MaxBytes {
		return "", &widgetdef.Error{Path: "face", Code: "too_long", Hint: "a face takes at most 64 KiB; send fewer or shorter map lines"}
	}
	return string(b), nil
}

func (s *Service) checkParts(ctx context.Context, owner string, face *widgetdef.Face, blocks widgetdef.Blocks, states widgetdef.States) error {
	if err := states.CheckStates(widgetdef.Actions(face, blocks)); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := widgetdef.CheckCodes(face, blocks); err != nil {
		return err
	}
	if err := ownRefs(owner, face, blocks); err != nil {
		return err
	}
	if err := s.checkLinks(ctx, face, blocks); err != nil {
		return err
	}
	if s.assets != nil {
		for _, id := range widgetdef.Assets(face, blocks) {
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
	face   string
	blocks string
	// cur is the widget the save replaces, nil for a new one, which goes to position.
	cur      *db.Widget
	position int64
}

// prepare is everything Define does before it writes, so a preview refuses exactly what a save would.
// states are the values a view keeps, nil for a widget no view draws.
func (s *Service) prepare(ctx context.Context, owner, id string, def Definition, states widgetdef.States) (prepared, error) {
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
	if err := s.checkParts(ctx, owner, def.Face, def.Blocks, states); err != nil {
		return prepared{}, err
	}
	def.Accent = cmp.Or(def.Accent, "primary")
	def.Size, def.Tone = cmp.Or(def.Size, "s"), cmp.Or(def.Tone, "plain")
	blocks, err := encode(def.Blocks)
	if err != nil {
		return prepared{}, err
	}
	face, err := encodeFace(def.Face)
	if err != nil {
		return prepared{}, err
	}
	p := prepared{def: def, face: face, blocks: blocks}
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
	p, err := s.prepare(ctx, owner, id, def, nil)
	if err != nil {
		return Preview{}, err
	}
	p.def.Version = widgetdef.Version
	shown := p.def.widget(id)
	shown.Maker = s.maker(ctx, owner)
	if p.cur != nil {
		shown.Size, shown.Tone = p.cur.Size, p.cur.Tone
	}
	view, err := widgetdef.RenderWith(shown, s.look(ctx))
	if err != nil {
		return Preview{}, err
	}
	view.Maker = ""
	return Preview{ID: id, Draft: p.def, View: view, Replaces: p.cur != nil}, nil
}

func (s *Service) Define(ctx context.Context, owner, id string, def Definition) (Widget, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	p, err := s.prepare(ctx, owner, id, def, nil)
	if err != nil {
		return Widget{}, err
	}
	if p.cur != nil && p.cur.Sizes != "" {
		return Widget{}, errView
	}
	def = p.def
	now := s.now().Unix()
	defer s.forget(id)
	if p.cur != nil {
		kept := readState(p.cur.State).after(def.Blocks, now)
		now = after(*p.cur, now)
		if err := s.q.UpdateWidgetDefinition(ctx, db.UpdateWidgetDefinitionParams{Title: def.Title, Icon: def.Icon, Accent: def.Accent, HideHeader: flag(def.HideHeader), Flush: flag(def.Flush), Mono: flag(def.Mono), Face: p.face, Blocks: p.blocks, State: kept.encode(), UpdatedAt: now, ID: id, Owner: owner}); err != nil {
			return Widget{}, err
		}
		return s.Get(ctx, id)
	}
	// A widget made again under the same id is another version too.
	now = max(now, s.gone[id]+1)
	if err := s.q.InsertWidget(ctx, db.InsertWidgetParams{ID: id, Owner: owner, Title: def.Title, Icon: def.Icon, Accent: def.Accent, HideHeader: flag(def.HideHeader), Flush: flag(def.Flush), Mono: flag(def.Mono), Face: p.face, Blocks: p.blocks, Size: def.Size, Tone: def.Tone, Position: p.position, CreatedAt: now, UpdatedAt: now}); err != nil {
		return Widget{}, err
	}
	return s.Get(ctx, id)
}

// after keeps updatedAt, the version a tap names, growing with every save within one second.
func after(cur db.Widget, now int64) int64 { return max(now, cur.UpdatedAt+1) }

// Update replaces the blocks of a widget and, when face is given, its face.
func (s *Service) Update(ctx context.Context, owner, id string, face *widgetdef.Face, blocks widgetdef.Blocks) (Widget, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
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
	if cur.Sizes != "" {
		return Widget{}, errView
	}
	if face == nil {
		face = fromRow(cur).Face
	}
	face = widgetdef.EnsureFace(face, blocks)
	widgetdef.Titled(blocks, cur.Title)
	w := widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: id, Title: cur.Title, Face: face, Blocks: blocks}
	if err := widgetdef.Check(&w, widgetdef.Stored); err != nil {
		return Widget{}, err
	}
	if err := s.checkParts(ctx, owner, face, blocks, nil); err != nil {
		return Widget{}, err
	}
	enc, err := encode(blocks)
	if err != nil {
		return Widget{}, err
	}
	faceText, err := encodeFace(face)
	if err != nil {
		return Widget{}, err
	}
	defer s.forget(id)
	now := s.now().Unix()
	if err := s.q.UpdateWidgetBlocks(ctx, db.UpdateWidgetBlocksParams{Face: faceText, Blocks: enc, State: readState(cur.State).after(blocks, now).encode(), UpdatedAt: after(cur, now), ID: id, Owner: owner}); err != nil {
		return Widget{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Remove(ctx context.Context, owner, id string) error {
	s.writes.Lock()
	defer s.writes.Unlock()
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
	defer s.forget(id)
	if cur.Sizes != "" {
		// Its view would draw it again, so removing it hides it.
		return s.q.HideWidget(ctx, id)
	}
	s.went(cur)
	return s.q.DeleteWidget(ctx, id)
}

// Get is a widget without the secrets of its reveal blocks.
func (s *Service) Get(ctx context.Context, id string) (Widget, error) {
	w, err := s.get(ctx, id)
	return w.withoutSecrets(), err
}

func (s *Service) get(ctx context.Context, id string) (Widget, error) {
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
	blocks, err := widgetdef.DropUnknown([]byte(w.Blocks))
	if err != nil || blocks == nil {
		blocks = widgetdef.Blocks{}
	}
	var face *widgetdef.Face
	if w.Face != "" {
		face = &widgetdef.Face{}
		if json.Unmarshal([]byte(w.Face), face) != nil {
			face = &widgetdef.Face{}
		}
	}
	widgetdef.Titled(blocks, w.Title)
	st := readState(w.State)
	blocks = st.with(blocks, false)
	return Widget{
		ID: w.ID, Owner: w.Owner, Title: w.Title, Icon: widgetdef.LegacyIcon(w.Icon, ""), Accent: w.Accent,
		HideHeader: w.HideHeader != 0, Flush: w.Flush != 0, Mono: w.Mono != 0, Face: face, Blocks: blocks,
		Size: w.Size, Tone: w.Tone, Position: w.Position, Hidden: w.Hidden != 0, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		Rev: w.Rev, Sizes: sizesOf(w.Sizes), ViewError: w.ViewError, Answers: st.Answers, state: st,
	}
}

// List is the widgets of an owner, all of them for "", without the secrets of their reveal blocks.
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
		out = append(out, fromRow(r).withoutSecrets())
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
	s.writes.Lock()
	defer s.writes.Unlock()
	w, err := s.get(ctx, id)
	if err != nil {
		return Widget{}, err
	}
	if err := s.showSize(ctx, w, l.Size); err != nil {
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

package home

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"math"
	"regexp"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

var ErrInvalid = errors.New("home: invalid layout")

const (
	MaxPerSource = 20
	MaxWidgets   = 100
	MaxItems     = 8
	MaxValues    = 48
	maxTitle     = 60
	maxText      = 280
	maxShort     = 40
	maxFailing   = 64
	sourceBudget = 2 * time.Second

	// KindPanel is a widget the panel fills with answers of other operations, whose scopes a reader of widgets may not have.
	KindPanel = "panel"
)

var (
	Sizes   = []string{"s", "m", "l", "w"}
	Tones   = []string{"plain", "tint", "solid"}
	Accents = []string{"primary", "brand", "agent", "ok", "warn", "danger", "neutral"}
	Kinds   = []string{"stat", "list", "text", "progress", "chart", "shortcuts", "gallery", "cta", KindPanel}
	Status  = []string{"ok", "warn", "off", "error", "busy"}
	idRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
)

func ValidSlug(s string) bool { return widgetdef.ValidSlug(s) }

func ValidRef(ref string) bool { return widgetdef.ValidRef(ref) }

func ValidRun(id string) bool { return widgetdef.ValidRun(id) }

type HomeWidgetShortcut struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Icon    string `json:"icon"`
	Accent  string `json:"accent,omitempty" enum:"primary,brand,agent,ok,warn,danger,neutral"`
	Run     string `json:"run"`
	Failing bool   `json:"failing,omitempty" doc:"The last run of the function failed"`
}

type HomeWidgetShot struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Failed bool   `json:"failed,omitempty"`
	Run    string `json:"run,omitempty"`
}

type HomeWidgetItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Value  string `json:"value,omitempty"`
	Status string `json:"status,omitempty" enum:"ok,warn,off,error,busy"`
}

type HomeWidgetBody struct {
	Kind       string               `json:"kind" enum:"stat,list,text,progress,chart,shortcuts,gallery,cta,panel" doc:"panel: only the owner's session gets it, and the panel fills it from other operations"`
	Value      string               `json:"value,omitempty"`
	Unit       string               `json:"unit,omitempty"`
	Delta      string               `json:"delta,omitempty"`
	Caption    string               `json:"caption,omitempty"`
	Text       string               `json:"text,omitempty"`
	Items      []HomeWidgetItem     `json:"items,omitempty"`
	Current    float64              `json:"current,omitempty"`
	Max        float64              `json:"max,omitempty"`
	Values     []float64            `json:"values,omitempty"`
	Link       string               `json:"link,omitempty"`
	Args       map[string]string    `json:"args,omitempty"`
	Shortcuts  []HomeWidgetShortcut `json:"shortcuts,omitempty"`
	Shots      []HomeWidgetShot     `json:"shots,omitempty"`
	Action     string               `json:"action,omitempty"`
	Run        string               `json:"run,omitempty"`
	RunFailing bool                 `json:"runFailing,omitempty" doc:"The last run of the action's function failed"`
}

type HomeWidget struct {
	ID        string         `json:"id"`
	Source    string         `json:"source"`
	Title     string         `json:"title"`
	Icon      string         `json:"icon"`
	Accent    string         `json:"accent" enum:"primary,brand,agent,ok,warn,danger,neutral"`
	Size      string         `json:"size" enum:"s,m,l,w"`
	Tone      string         `json:"tone" enum:"plain,tint,solid"`
	By        string         `json:"by"`
	Skill     string         `json:"skill,omitempty"`
	UpdatedAt int64          `json:"updatedAt,omitempty"`
	Rev       int64          `json:"rev,omitempty" doc:"Grows with every tap and save of the widget"`
	Hidden    bool           `json:"hidden"`
	Builtin   bool           `json:"builtin"`
	Body      HomeWidgetBody `json:"body"`
	// Definition is a widget of the label kit's schema in the panel's form; when set, the panel renders it instead of Body.
	Definition *widgetdef.WidgetDefinition `json:"definition,omitempty"`
	// BySize are the other sizes of a widget that a view draws each on its own; only the one shown leaves the server.
	BySize    map[string]*widgetdef.WidgetDefinition `json:"-"`
	Table     *HomeTable                             `json:"table,omitempty" doc:"The big table behind the widget, when the view of a skill that draws it names one"`
	Sizes     []string                               `json:"sizes,omitempty" enum:"s,m,l,w" maxItems:"4" doc:"The only sizes the widget can have; absent when it takes any"`
	ViewError string                                 `json:"viewError,omitempty" doc:"Why the widget is older than its data: the skill's view failed"`
	Failing   []string                               `json:"failing,omitempty" maxItems:"64" doc:"Actions of the definition whose function's last run failed"`
	Paused    []string                               `json:"paused,omitempty" maxItems:"64" doc:"Actions of the definition whose skill is paused because its app is not installed; shown off"`
	Taps      map[string]string                      `json:"taps,omitempty" doc:"The action id of everything that can be pressed, by its place in the definition; widgets-tap takes it"`
}

// HomeTable is what views-table needs, with the widget's skill, to open its table.
type HomeTable struct {
	View  string `json:"view"`
	Title string `json:"title,omitempty"`
}

// ShowSize puts the widget in a size it can have; another one leaves it as it is.
func (w *HomeWidget) ShowSize(size string) {
	if !slices.Contains(Sizes, size) || len(w.Sizes) > 0 && !slices.Contains(w.Sizes, size) || size == w.Size {
		return
	}
	if len(w.Sizes) > 0 {
		def := w.BySize[size]
		if def == nil {
			return
		}
		w.Definition, w.Title, w.Taps = def, textcap.Line(def.Title, maxTitle), widgetdef.TapIDs(*def)
	}
	w.Size = size
}

type WidgetSource interface {
	Name() string
	Widgets(ctx context.Context) ([]HomeWidget, error)
}

type SourceFunc struct {
	ID string
	Fn func(ctx context.Context) ([]HomeWidget, error)
}

func (f SourceFunc) Name() string                                      { return f.ID }
func (f SourceFunc) Widgets(ctx context.Context) ([]HomeWidget, error) { return f.Fn(ctx) }

type Service struct {
	st      *store.Store
	log     *slog.Logger
	sources []source
	server  ServerReader
}

type source struct {
	WidgetSource
	builtin bool
}

func New(st *store.Store, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{st: st, log: log}
}

func (s *Service) Add(src WidgetSource) { s.add(src, false) }

func (s *Service) AddBuiltin(src WidgetSource) { s.add(src, true) }

func (s *Service) add(src WidgetSource, builtin bool) {
	if src != nil && idRe.MatchString(src.Name()) {
		s.sources = append(s.sources, source{src, builtin})
	}
}

func oneOf(v string, set []string, def string) string {
	if slices.Contains(set, v) {
		return v
	}
	return def
}

func finite(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// Shown is one widget of a source as Widgets answers it, before the owner's layout.
func Shown(src string, w HomeWidget) (HomeWidget, bool) { return clean(src, false, w) }

func clean(src string, builtin bool, w HomeWidget) (HomeWidget, bool) {
	if !idRe.MatchString(w.ID) {
		return HomeWidget{}, false
	}
	w.ID = src + ":" + w.ID
	w.Source = src
	w.Title = textcap.Line(w.Title, maxTitle)
	w.Icon = oneOf(w.Icon, icons, "layout-grid")
	w.Accent = oneOf(w.Accent, Accents, "primary")
	w.Size = oneOf(w.Size, Sizes, "s")
	w.Tone = oneOf(w.Tone, Tones, "plain")
	w.By = textcap.Line(w.By, maxShort)
	if builtin || !ValidSlug(w.Skill) {
		w.Skill = ""
	}
	w.Hidden = false
	w.Builtin = builtin
	if w.Definition != nil {
		if builtin || widgetdef.Check(w.Definition, widgetdef.View) != nil {
			return HomeWidget{}, false
		}
		w.Title = textcap.Line(w.Definition.Title, maxTitle)
		w.Body = HomeWidgetBody{Kind: "text"}
		var failing []string
		for _, ref := range w.Failing {
			if len(failing) < maxFailing && ValidRef(ref) && !slices.Contains(failing, ref) {
				failing = append(failing, ref)
			}
		}
		w.Failing = failing
		w.Paused = cleanRefs(w.Paused)
		w.ViewError = textcap.Line(w.ViewError, maxText)
		maps.DeleteFunc(w.BySize, func(size string, def *widgetdef.WidgetDefinition) bool {
			return !slices.Contains(w.Sizes, size) || widgetdef.Check(def, widgetdef.View) != nil
		})
		w.Taps = widgetdef.TapIDs(*w.Definition)
		return w, w.Title != ""
	}
	w.Failing, w.Sizes, w.BySize, w.ViewError, w.Table = nil, nil, nil, "", nil
	w.Paused, w.Taps = nil, nil
	b := &w.Body
	b.Kind = oneOf(b.Kind, Kinds, "text")
	if b.Kind == KindPanel && !builtin {
		b.Kind = "text"
	}
	b.Value = textcap.Line(b.Value, maxShort)
	b.Unit = textcap.Line(b.Unit, maxShort)
	b.Delta = textcap.Line(b.Delta, maxShort)
	b.Caption = textcap.Line(b.Caption, maxTitle)
	b.Text = textcap.Clean(b.Text, maxText)
	b.Link = oneOf(b.Link, links, "")
	b.Current, b.Max = finite(b.Current), finite(b.Max)
	if b.Max <= 0 {
		b.Current, b.Max = 0, 0
	}
	b.Current = min(max(b.Current, 0), b.Max)
	if len(b.Values) > MaxValues {
		b.Values = b.Values[len(b.Values)-MaxValues:]
	}
	vals := make([]float64, len(b.Values))
	for i, v := range b.Values {
		vals[i] = finite(v)
	}
	b.Values = vals
	if len(b.Items) > MaxItems {
		b.Items = b.Items[:MaxItems]
	}
	items := make([]HomeWidgetItem, 0, len(b.Items))
	for _, it := range b.Items {
		items = append(items, HomeWidgetItem{
			ID:     textcap.Line(it.ID, maxShort),
			Title:  textcap.Line(it.Title, maxTitle),
			Detail: textcap.Line(it.Detail, maxTitle),
			Value:  textcap.Line(it.Value, maxShort),
			Status: oneOf(it.Status, Status, ""),
		})
	}
	b.Items = items
	b.Shortcuts = cleanShortcuts(b.Shortcuts)
	b.Shots = cleanShots(b.Shots)
	b.Action = textcap.Line(b.Action, maxShort)
	if !ValidRef(b.Run) {
		b.Run = ""
	}
	if b.Kind == "cta" && (b.Run == "" || b.Action == "") {
		b.Kind, b.Action, b.Run = "text", "", ""
	}
	if len(b.Args) > 0 {
		args := make(map[string]string, min(len(b.Args), MaxItems))
		keys := slices.Sorted(maps.Keys(b.Args))
		for _, k := range keys {
			if len(args) == MaxItems {
				break
			}
			if idRe.MatchString(k) {
				args[k] = textcap.Line(b.Args[k], maxShort)
			}
		}
		b.Args = args
	}
	return w, w.Title != ""
}

func cleanShortcuts(in []HomeWidgetShortcut) []HomeWidgetShortcut {
	if len(in) == 0 {
		return nil
	}
	out := make([]HomeWidgetShortcut, 0, min(len(in), MaxItems))
	seen := map[string]bool{}
	for _, sc := range in {
		if len(out) == MaxItems {
			break
		}
		id, label := textcap.Line(sc.ID, maxShort), textcap.Line(sc.Label, maxShort)
		if id == "" || label == "" || seen[id] || !ValidRef(sc.Run) {
			continue
		}
		seen[id] = true
		out = append(out, HomeWidgetShortcut{ID: id, Label: label, Icon: oneOf(sc.Icon, icons, "zap"), Accent: oneOf(sc.Accent, Accents, ""), Run: sc.Run, Failing: sc.Failing})
	}
	return out
}

func cleanShots(in []HomeWidgetShot) []HomeWidgetShot {
	if len(in) == 0 {
		return nil
	}
	out := make([]HomeWidgetShot, 0, min(len(in), MaxItems))
	seen := map[string]bool{}
	for _, sh := range in {
		if len(out) == MaxItems {
			break
		}
		id, label := textcap.Line(sh.ID, maxShort), textcap.Line(sh.Label, maxTitle)
		if id == "" || label == "" || seen[id] {
			continue
		}
		seen[id] = true
		run := sh.Run
		if !ValidRun(run) {
			run = ""
		}
		out = append(out, HomeWidgetShot{ID: id, Label: label, Failed: sh.Failed, Run: run})
	}
	return out
}

func (s *Service) collect(ctx context.Context, src source) (out []HomeWidget) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Warn("widget source panicked", "source", src.Name())
			out = nil
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, sourceBudget)
	defer cancel()
	ws, err := src.Widgets(ctx)
	if err != nil {
		s.log.Info("widget source failed", "source", src.Name())
		return nil
	}
	seen := map[string]bool{}
	for _, w := range ws {
		if len(out) == MaxPerSource {
			break
		}
		if c, ok := clean(src.Name(), src.builtin, w); ok && !seen[c.ID] {
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	return out
}

type HomeWidgets struct {
	Items  []HomeWidget `json:"items"`
	Hidden []HomeWidget `json:"hidden"`
}

// ForOthers is the answer for everyone but the owner's session. Ids of presses are made of what a widget says, some of
// which may be hidden from the caller, and only the owner's session can press. Widgets the panel fills are left out.
func (w HomeWidgets) ForOthers() any {
	number := func(in []HomeWidget) []HomeWidget {
		out := slices.DeleteFunc(slices.Clone(in), func(w HomeWidget) bool { return w.Body.Kind == KindPanel })
		for i := range out {
			out[i].Taps = widgetdef.NumberTaps(out[i].Taps, widgetdef.Numbered())
		}
		return out
	}
	w.Items, w.Hidden = number(w.Items), number(w.Hidden)
	return w
}

// ordered are all widgets as they are laid out, hidden ones in their places, and the layout they follow.
func (s *Service) ordered(ctx context.Context) ([]HomeWidget, map[string]db.HomeLayout, error) {
	rows, err := s.st.Q.HomeLayoutList(ctx)
	if err != nil {
		return nil, nil, err
	}
	layout := make(map[string]db.HomeLayout, len(rows))
	for _, r := range rows {
		layout[r.WidgetID] = r
	}
	var all []HomeWidget
	seenSrc := map[string]bool{}
	for _, src := range s.sources {
		if seenSrc[src.Name()] {
			continue
		}
		seenSrc[src.Name()] = true
		all = append(all, s.collect(ctx, src)...)
	}
	for i := range all {
		if l, ok := layout[all[i].ID]; ok {
			all[i].ShowSize(l.Size)
			all[i].Tone = oneOf(l.Tone, Tones, all[i].Tone)
			all[i].Hidden = l.Hidden != 0
		}
	}
	slices.SortStableFunc(all, func(a, b HomeWidget) int {
		la, oka := layout[a.ID]
		lb, okb := layout[b.ID]
		switch {
		case oka && okb:
			return cmp.Or(cmp.Compare(la.Position, lb.Position), cmp.Compare(a.ID, b.ID))
		case oka:
			return -1
		case okb:
			return 1
		}
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.ID, b.ID))
	})
	return all, layout, nil
}

// builtinScopes guard what Popcan's own widgets are made of.
var builtinScopes = map[string]string{"inbox": "inbox.read", "backups": "backups.read", "wallet": "wallet.read", "news": "link.read"}

func (w HomeWidget) shownTo(p auth.Principal) bool {
	if p.Kind == "owner" {
		return true
	}
	scope := builtinScopes[w.Source]
	return w.Body.Kind != KindPanel && (!w.Builtin || scope == "" || p.Can(scope))
}

func (s *Service) Widgets(ctx context.Context) (HomeWidgets, error) {
	all, _, err := s.ordered(ctx)
	if err != nil {
		return HomeWidgets{}, err
	}
	out := HomeWidgets{Items: []HomeWidget{}, Hidden: []HomeWidget{}}
	p, asked := api.PrincipalFrom(ctx)
	for _, w := range all {
		if asked && !w.shownTo(p) {
			continue
		}
		if len(out.Items)+len(out.Hidden) == MaxWidgets {
			break
		}
		if w.Hidden {
			out.Hidden = append(out.Hidden, w)
		} else {
			out.Items = append(out.Items, w)
		}
	}
	return out, nil
}

// Hidden are the ids of the widgets the owner hid on the Overview.
func (s *Service) Hidden(ctx context.Context) (map[string]bool, error) {
	rows, err := s.st.Q.HomeLayoutList(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		if r.Hidden != 0 {
			out[r.WidgetID] = true
		}
	}
	return out, nil
}

type HomeLayoutEntry struct {
	ID     string `json:"id" maxLength:"130"`
	Size   string `json:"size,omitempty" enum:"s,m,l,w"`
	Tone   string `json:"tone,omitempty" enum:"plain,tint,solid"`
	Hidden bool   `json:"hidden,omitempty"`
}

func validID(v string) bool {
	for i := range len(v) {
		if v[i] == ':' {
			return idRe.MatchString(v[:i]) && idRe.MatchString(v[i+1:])
		}
	}
	return false
}

func (s *Service) SetLayout(ctx context.Context, entries []HomeLayoutEntry) error {
	if len(entries) > MaxWidgets*2 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !validID(e.ID) || seen[e.ID] || (e.Size != "" && !slices.Contains(Sizes, e.Size)) || (e.Tone != "" && !slices.Contains(Tones, e.Tone)) {
			return ErrInvalid
		}
		seen[e.ID] = true
	}
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.HomeLayoutClear(ctx); err != nil {
			return err
		}
		for i, e := range entries {
			hidden := int64(0)
			if e.Hidden {
				hidden = 1
			}
			if err := q.HomeLayoutPut(ctx, db.HomeLayoutPutParams{WidgetID: e.ID, Position: int64(i), Size: e.Size, Tone: e.Tone, Hidden: hidden}); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetLayoutForOthers saves the layout of a caller that does not see every widget: the others stay as they are.
func (s *Service) SetLayoutForOthers(ctx context.Context, entries []HomeLayoutEntry) error {
	all, layout, err := s.ordered(ctx)
	if err != nil {
		return err
	}
	p, _ := api.PrincipalFrom(ctx)
	unseen := map[string]bool{}
	for _, w := range all {
		unseen[w.ID] = !w.shownTo(p)
	}
	merged := slices.DeleteFunc(slices.Clone(entries), func(e HomeLayoutEntry) bool { return unseen[e.ID] })
	for i, w := range all {
		if _, placed := layout[w.ID]; placed && unseen[w.ID] {
			merged = slices.Insert(merged, min(i, len(merged)), HomeLayoutEntry{ID: w.ID, Size: w.Size, Tone: w.Tone, Hidden: w.Hidden})
		}
	}
	return s.SetLayout(ctx, merged)
}

func (s *Service) Reset(ctx context.Context) error { return s.st.Q.HomeLayoutClear(ctx) }

func cleanRefs(in []string) []string {
	var out []string
	for _, ref := range in {
		if len(out) < maxFailing && ValidRef(ref) && !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	return out
}

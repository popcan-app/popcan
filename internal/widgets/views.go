package widgets

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// Drawn is one size of a widget that a view made.
type Drawn struct {
	Size string
	Def  Definition
}

var errView = fmt.Errorf("%w: this widget is drawn by a view of the skill; change the view or its data", ErrInvalid)

// States are the values a view of an owner reads with useState, as the owner's taps left them.
func (s *Service) States(ctx context.Context, owner, id string) (widgetdef.States, error) {
	w, err := s.q.GetWidget(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && w.Owner != owner {
		return nil, nil
	}
	return readState(w.State).Kept.Values, err
}

// Publish stores what a view drew, every size of it, as one, and keeps the values named in states and no others, also
// not those in broke, with which it could not be drawn. save writes the trees, by size, in the same transaction.
func (s *Service) Publish(ctx context.Context, owner, id string, drawn []Drawn, states, broke widgetdef.States, save func(q *db.Queries, trees map[string]string) error) error {
	if len(drawn) == 0 {
		return ErrInvalid
	}
	s.writes.Lock()
	defer s.writes.Unlock()
	var (
		sizes []string
		all   []widgetdef.Blocks
		trees = map[string]string{}
		shown prepared
	)
	for i, d := range drawn {
		if !slices.Contains(Sizes, d.Size) || slices.Contains(sizes, d.Size) {
			return invalid("sizes", "enum")
		}
		d.Def.Size = d.Size
		p, err := s.prepare(ctx, owner, id, d.Def, states)
		if err != nil {
			return fmt.Errorf("size %s: %w", d.Size, err)
		}
		tree, err := json.Marshal(p.def)
		if err != nil {
			return ErrInvalid
		}
		sizes, trees[d.Size] = append(sizes, d.Size), string(tree)
		if i == 0 || p.cur != nil && p.cur.Size == d.Size {
			shown = p
		}
		all = append(all, p.def.Blocks)
	}
	def, now := shown.def, s.now().Unix()
	defer s.forget(id)
	return s.tx(ctx, func(q *db.Queries) error {
		if cur := shown.cur; cur != nil {
			was := readState(cur.State)
			kept := was.afterSizes(all, now)
			kept.Kept = was.Kept.Without(broke).Declare(states)
			if err := q.UpdateWidgetDefinition(ctx, db.UpdateWidgetDefinitionParams{Title: def.Title, Icon: def.Icon, Accent: def.Accent, HideHeader: flag(def.HideHeader), Flush: flag(def.Flush), Mono: flag(def.Mono), Face: shown.face, Blocks: shown.blocks, State: kept.encode(), UpdatedAt: after(*cur, now), ID: id, Owner: owner}); err != nil {
				return err
			}
			if cur.Size != def.Size {
				if err := q.UpdateWidgetLayout(ctx, db.UpdateWidgetLayoutParams{Size: def.Size, Tone: cur.Tone, Position: cur.Position, Hidden: cur.Hidden, ID: id}); err != nil {
					return err
				}
			}
		} else {
			at := max(now, s.gone[id]+1)
			if err := q.InsertWidget(ctx, db.InsertWidgetParams{ID: id, Owner: owner, Title: def.Title, Icon: def.Icon, Accent: def.Accent, HideHeader: flag(def.HideHeader), Flush: flag(def.Flush), Mono: flag(def.Mono), Face: shown.face, Blocks: shown.blocks, Size: def.Size, Tone: def.Tone, Position: shown.position, CreatedAt: at, UpdatedAt: at}); err != nil {
				return err
			}
			if fresh := (state{Kept: widgetdef.Kept{Initial: states}}).encode(); fresh != "" {
				if err := q.UpdateWidgetState(ctx, db.UpdateWidgetStateParams{State: fresh, ID: id}); err != nil {
					return err
				}
			}
		}
		if err := q.SetWidgetView(ctx, db.SetWidgetViewParams{Sizes: strings.Join(sizes, ","), ID: id, Owner: owner}); err != nil {
			return err
		}
		return save(q, trees)
	})
}

// ViewFailed keeps the widget as it was drawn last and tells the owner why it is not newer.
func (s *Service) ViewFailed(ctx context.Context, owner, id, why string) error {
	defer s.forget(id)
	return s.q.SetWidgetViewError(ctx, db.SetWidgetViewErrorParams{ViewError: why, ID: id, Owner: owner})
}

// Unpublish removes a widget whose view is gone.
func (s *Service) Unpublish(ctx context.Context, owner, id string) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	cur, err := s.q.GetWidget(ctx, id)
	if err != nil || cur.Owner != owner || cur.Sizes == "" {
		return nil
	}
	defer s.forget(id)
	s.went(cur)
	return s.q.DeleteWidget(ctx, id)
}

// RemoveOwner removes every widget of an owner, also those a view drew.
func (s *Service) RemoveOwner(ctx context.Context, owner string) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	rows, err := s.q.ListWidgetsByOwner(ctx, owner)
	if err != nil {
		return err
	}
	for _, r := range rows {
		s.went(r)
		if err := s.q.DeleteWidget(ctx, r.ID); err != nil {
			return err
		}
		s.forget(r.ID)
	}
	return nil
}

func (s *Service) went(cur db.Widget) {
	if len(s.gone) >= MaxTotal {
		clear(s.gone)
	}
	s.gone[cur.ID] = cur.UpdatedAt
}

func sizesOf(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// inSize is the widget as its view drew it for another size.
func (w Widget) inSize(size, tree string) (Widget, bool) {
	var def struct {
		Definition
		Blocks json.RawMessage `json:"blocks"`
	}
	if json.Unmarshal([]byte(tree), &def) != nil {
		return w, false
	}
	blocks, err := widgetdef.DropUnknown(def.Blocks)
	if err != nil {
		return w, false
	}
	if blocks == nil {
		blocks = widgetdef.Blocks{}
	}
	widgetdef.Titled(blocks, def.Title)
	w.Size, w.Title, w.Icon, w.Accent = size, def.Title, widgetdef.LegacyIcon(def.Icon, ""), def.Accent
	w.HideHeader, w.Flush, w.Mono, w.Face = def.HideHeader, def.Flush, def.Mono, def.Face
	w.Blocks = w.state.with(blocks, false)
	return w, true
}

// variants are the sizes a view drew of a widget, the one the widget is in first. Any other widget is its only variant.
func (s *Service) variants(ctx context.Context, w Widget) ([]Widget, error) {
	out := []Widget{w}
	if len(w.Sizes) < 2 {
		return out, nil
	}
	rows, err := s.q.ItemViews(ctx, db.ItemViewsParams{Kind: "widget", Item: w.ID})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Size == w.Size || !slices.Contains(w.Sizes, r.Size) {
			continue
		}
		if v, ok := w.inSize(r.Size, r.Tree); ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// drawing is what a view stored of a widget.
type drawing struct {
	trees map[string]string
	table *home.HomeTable
}

// drawings are the stored sizes of every widget a view made.
func (s *Service) drawings(ctx context.Context) (map[string]drawing, error) {
	rows, err := s.q.ListWidgetTrees(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]drawing{}
	for _, r := range rows {
		d, ok := out[r.Item]
		if !ok {
			d.trees = map[string]string{}
		}
		d.trees[r.Size] = r.Tree
		if r.Tables != "" && d.table == nil {
			var t struct {
				Title string `json:"title"`
			}
			_ = json.Unmarshal([]byte(r.Tables), &t)
			d.table = &home.HomeTable{View: r.Name, Title: t.Title}
		}
		out[r.Item] = d
	}
	return out, nil
}

// Size is a widget in one size, for a view that draws each on its own.
func (s *Service) Size(ctx context.Context, id, size string) (Widget, error) {
	w, err := s.get(ctx, id)
	if err != nil {
		return Widget{}, err
	}
	all, err := s.variants(ctx, w)
	if err != nil {
		return Widget{}, err
	}
	if i := slices.IndexFunc(all, func(v Widget) bool { return v.Size == size }); i >= 0 {
		return all[i], nil
	}
	return all[0], nil
}

// Stored is a widget as it is kept: its definition, and how each size is shown.
type Stored struct {
	Owner string `json:"-"`
	// Drafts are the stored definitions behind View and Sizes, for the pictures they name.
	Drafts []Definition `json:"-"`
	// In are the sizes a view drew.
	In []string `json:"-"`
	// Stale says why the widget is older than its data.
	Stale string `json:"stale,omitempty"`
	// Weather says that it was drawn with the weather, whose source has to be named.
	Weather bool                                  `json:"weather,omitempty"`
	ID      string                                `json:"id"`
	Draft   Definition                            `json:"draft"`
	View    widgetdef.WidgetDefinition            `json:"view"`
	Sizes   map[string]widgetdef.WidgetDefinition `json:"sizes,omitempty"`
}

// Stored answers a widget without its secrets.
func (s *Service) Stored(ctx context.Context, id string) (Stored, error) {
	w, err := s.get(ctx, id)
	if err != nil {
		return Stored{}, err
	}
	all, err := s.variants(ctx, w)
	if err != nil {
		return Stored{}, err
	}
	out := Stored{ID: id, Owner: w.Owner, In: w.Sizes, Stale: w.ViewError}
	if len(w.Sizes) > 0 {
		rows, err := s.q.ItemViews(ctx, db.ItemViewsParams{Kind: "widget", Item: w.ID})
		if err != nil {
			return Stored{}, err
		}
		out.Weather = slices.ContainsFunc(rows, func(r db.RenderedView) bool {
			_, v, ok := strings.Cut(r.Signals, "w")
			return ok && v != "" && v != "-"
		})
	}
	maker := s.maker(ctx, w.Owner)
	for i, v := range all {
		v.Tone = w.Tone
		v = v.withoutSecrets()
		out.Drafts = append(out.Drafts, v.definition())
		d, _ := viewOf(v, maker, s.look(ctx))
		d.Size, d.Tone = v.Size, v.Tone
		if i == 0 {
			out.View, out.Draft = d, v.definition()
		}
		if len(w.Sizes) > 0 {
			if out.Sizes == nil {
				out.Sizes = map[string]widgetdef.WidgetDefinition{}
			}
			out.Sizes[v.Size] = d
		}
	}
	return out, nil
}

func (w Widget) definition() Definition {
	return Definition{Version: widgetdef.Version, Title: w.Title, Icon: w.Icon, Accent: w.Accent, Tone: w.Tone, Size: w.Size, HideHeader: w.HideHeader, Flush: w.Flush, Mono: w.Mono, Face: w.Face, Blocks: w.Blocks}
}

// showSize puts the tree of a size into the widget's own row, which every reader of one widget uses.
func (s *Service) showSize(ctx context.Context, w Widget, size string) error {
	if len(w.Sizes) == 0 || w.Size == size {
		return nil
	}
	if !slices.Contains(w.Sizes, size) {
		return invalid("size", "enum")
	}
	rows, err := s.q.ItemViews(ctx, db.ItemViewsParams{Kind: "widget", Item: w.ID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Size != size {
			continue
		}
		var def struct {
			Face   json.RawMessage `json:"face"`
			Blocks json.RawMessage `json:"blocks"`
		}
		if json.Unmarshal([]byte(r.Tree), &def) != nil {
			return ErrInvalid
		}
		return s.q.ShowWidgetSize(ctx, db.ShowWidgetSizeParams{Face: string(def.Face), Blocks: string(def.Blocks), ID: w.ID})
	}
	return errors.Join(ErrInvalid, ErrNotFound)
}

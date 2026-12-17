package widgets

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const HomeSource = "agents"

// View renders a widget for the panel: codes encoded, images under /media/. A block that no longer renders is left out.
func View(w Widget) widgetdef.WidgetDefinition {
	v, _ := viewOf(w, "", nil)
	return v
}

// viewOf also tells which stored block each shown one is, nil when they are the same.
func viewOf(w Widget, maker string, look widgetdef.Look) (widgetdef.WidgetDefinition, []int) {
	w.Blocks = w.state.with(w.Blocks, true)
	v, from := draw(w, maker, look)
	v.Maker = ""
	return v, from
}

func draw(w Widget, maker string, look widgetdef.Look) (widgetdef.WidgetDefinition, []int) {
	def := widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: w.ID, Title: w.Title, Icon: w.Icon, Accent: w.Accent, HideHeader: w.HideHeader, Flush: w.Flush, Mono: w.Mono, Maker: maker, Face: w.Face, Blocks: w.Blocks}
	if v, err := widgetdef.RenderWith(def, look); err == nil {
		return v, nil
	}
	def.Face = drawable(def)
	kept, from := widgetdef.Blocks{}, []int{}
	for i, b := range w.Blocks {
		one := def
		one.Blocks = widgetdef.Blocks{b}
		if _, err := widgetdef.Render(one); err == nil {
			kept, from = append(kept, b), append(from, i)
		}
	}
	def.Blocks = kept
	if v, err := widgetdef.RenderWith(def, look); err == nil {
		return v, from
	}
	def.Blocks = widgetdef.Blocks{}
	return def, []int{}
}

// drawable is the widget's face, without its picture and code when they can no longer be drawn.
func drawable(def widgetdef.WidgetDefinition) *widgetdef.Face {
	if def.Face == nil {
		return nil
	}
	plain := &widgetdef.Face{FaceWords: def.Face.FaceWords, Palette: def.Face.Palette}
	words := *def.Face
	words.Picture, words.Code, words.Layout = nil, nil, ""
	for _, f := range []*widgetdef.Face{def.Face, &words, plain} {
		one := def
		one.Face, one.Blocks = f, widgetdef.Blocks{}
		if _, err := widgetdef.Render(one); err == nil {
			return f
		}
	}
	return &widgetdef.Face{}
}

func ToHome(w Widget) (home.HomeWidget, bool) {
	return toHome(w, View, MakerName(w.Owner))
}

func toHome(w Widget, view func(Widget) widgetdef.WidgetDefinition, by string) (home.HomeWidget, bool) {
	if w.Hidden || len(w.Blocks) == 0 && w.Face == nil {
		return home.HomeWidget{}, false
	}
	skill, _ := strings.CutPrefix(w.Owner, "skill:")
	if skill == w.Owner {
		skill = ""
	}
	def := view(w)
	if len(def.Blocks) == 0 && def.Face == nil {
		return home.HomeWidget{}, false
	}
	return home.HomeWidget{
		Sizes: w.Sizes, ViewError: w.ViewError,
		ID: w.ID, Title: w.Title, Icon: w.Icon, Accent: w.Accent, Size: w.Size, Tone: w.Tone,
		By: by, Skill: skill, UpdatedAt: w.UpdatedAt, Rev: w.Rev, Body: home.HomeWidgetBody{Kind: "text"}, Definition: &def,
	}, true
}

type cachedView struct {
	key string
	def widgetdef.WidgetDefinition
}

func viewID(id, size string) string { return id + "/" + size }

func viewKey(w Widget, maker string) string {
	return fmt.Sprintf("%d|%d|%q|%q|%q|%q|%t|%t|%t", w.UpdatedAt, w.Rev, maker, w.Title, w.Icon, w.Accent, w.HideHeader, w.Flush, w.Mono)
}

func (s *Service) forget(id string) {
	s.mu.Lock()
	delete(s.views, id)
	for _, size := range Sizes {
		delete(s.views, viewID(id, size))
	}
	s.gen++
	s.mu.Unlock()
	s.bell.ring()
}

func (s *Service) Home() home.WidgetSource {
	return home.SourceFunc{ID: HomeSource, Fn: func(ctx context.Context) ([]home.HomeWidget, error) {
		s.mu.Lock()
		gen := s.gen
		s.mu.Unlock()
		list, err := s.List(ctx, "")
		if err != nil {
			return nil, err
		}
		stored, err := s.drawings(ctx)
		if err != nil {
			return nil, err
		}
		sized := map[string][]Widget{}
		for _, w := range list {
			for _, size := range w.Sizes {
				if v, ok := w.inSize(size, stored[w.ID].trees[size]); ok && size != w.Size {
					sized[w.ID] = append(sized[w.ID], v.withoutSecrets())
				}
			}
		}
		makers := make(map[string]string, len(list))
		for _, w := range list {
			if _, known := makers[w.Owner]; !known {
				makers[w.Owner] = s.maker(ctx, w.Owner)
			}
		}
		s.mu.Lock()
		if s.gen == gen {
			kept := make(map[string]cachedView, len(list))
			for _, w := range list {
				for _, v := range append([]Widget{w}, sized[w.ID]...) {
					at := viewID(v.ID, v.Size)
					if c, ok := s.views[at]; ok && c.key == viewKey(v, makers[v.Owner]) {
						kept[at] = c
					}
				}
			}
			s.views = kept
		}
		s.mu.Unlock()
		view := func(w Widget) widgetdef.WidgetDefinition {
			maker := makers[w.Owner]
			key := viewKey(w, maker)
			s.mu.Lock()
			c, ok := s.views[viewID(w.ID, w.Size)]
			s.mu.Unlock()
			if ok && c.key == key {
				return c.def
			}
			def, _ := viewOf(w, maker, s.look(ctx))
			s.mu.Lock()
			if s.gen == gen && ctx.Err() == nil {
				if s.views == nil {
					s.views = map[string]cachedView{}
				}
				s.views[viewID(w.ID, w.Size)] = cachedView{key: key, def: def}
			}
			s.mu.Unlock()
			return def
		}
		out := make([]home.HomeWidget, 0, min(len(list), home.MaxPerSource))
		for _, w := range list {
			if len(out) == home.MaxPerSource {
				break
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if slug, ok := strings.CutPrefix(w.Owner, "skill:"); ok && s.paused != nil && s.paused(ctx, slug) {
				continue
			}
			if hw, ok := toHome(w, view, makers[w.Owner]); ok {
				if slug, drawn := strings.CutPrefix(w.Owner, "skill:"); drawn && len(w.Sizes) > 0 && s.seen != nil {
					s.seen(slug, w.ID)
				}
				hw.Table = stored[w.ID].table
				for _, v := range sized[w.ID] {
					if hw.BySize == nil {
						hw.BySize = map[string]*widgetdef.WidgetDefinition{}
					}
					def := view(v)
					hw.BySize[v.Size] = &def
				}
				out = append(out, hw)
			}
		}
		s.markFailing(ctx, out)
		return out, nil
	}}
}

func refs(w home.HomeWidget) []string {
	if w.Definition == nil {
		return nil
	}
	var out []string
	for _, def := range append([]*widgetdef.WidgetDefinition{w.Definition}, slices.Collect(maps.Values(w.BySize))...) {
		for _, a := range widgetdef.Actions(def.Face, def.Blocks) {
			if widgetdef.ValidRef(a) && !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	slices.Sort(out)
	return out
}

func (s *Service) markPaused(ctx context.Context, ws []home.HomeWidget) {
	if s.paused == nil {
		return
	}
	for i := range ws {
		for _, r := range refs(ws[i]) {
			if slug, _, _ := strings.Cut(r, "#"); s.paused(ctx, slug) && !slices.Contains(ws[i].Paused, r) {
				ws[i].Paused = append(ws[i].Paused, r)
			}
		}
	}
}

func (s *Service) markFailing(ctx context.Context, ws []home.HomeWidget) {
	s.markPaused(ctx, ws)
	if s.health == nil {
		return
	}
	var all []string
	for _, w := range ws {
		all = append(all, refs(w)...)
	}
	if len(all) == 0 {
		return
	}
	failing := s.health(ctx, all)
	for i := range ws {
		for _, r := range refs(ws[i]) {
			if failing[r] {
				ws[i].Failing = append(ws[i].Failing, r)
			}
		}
	}
}

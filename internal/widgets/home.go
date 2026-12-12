package widgets

import (
	"context"
	"strings"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const HomeSource = "agents"

// View renders a widget for the panel: codes encoded, images under /media/. A block that no longer renders is left out.
func View(w Widget) widgetdef.WidgetDefinition {
	def := widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: w.ID, Title: w.Title, Icon: w.Icon, Accent: w.Accent, HideHeader: w.HideHeader, Flush: w.Flush, Mono: w.Mono, Blocks: w.Blocks}
	if v, err := widgetdef.Render(def); err == nil {
		return v
	}
	kept := widgetdef.Blocks{}
	for _, b := range w.Blocks {
		one := def
		one.Blocks = widgetdef.Blocks{b}
		if _, err := widgetdef.Render(one); err == nil {
			kept = append(kept, b)
		}
	}
	def.Blocks = kept
	if v, err := widgetdef.Render(def); err == nil {
		return v
	}
	def.Blocks = widgetdef.Blocks{}
	return def
}

func ToHome(w Widget) (home.HomeWidget, bool) {
	if w.Hidden || len(w.Blocks) == 0 {
		return home.HomeWidget{}, false
	}
	skill, _ := strings.CutPrefix(w.Owner, "skill:")
	if skill == w.Owner {
		skill = ""
	}
	def := View(w)
	if len(def.Blocks) == 0 {
		return home.HomeWidget{}, false
	}
	return home.HomeWidget{
		ID: w.ID, Title: w.Title, Icon: w.Icon, Accent: w.Accent, Size: w.Size, Tone: w.Tone,
		By: w.Owner, Skill: skill, UpdatedAt: w.UpdatedAt, Body: home.HomeWidgetBody{Kind: "text"}, Definition: &def,
	}, true
}

func (s *Service) Home() home.WidgetSource {
	return home.SourceFunc{ID: HomeSource, Fn: func(ctx context.Context) ([]home.HomeWidget, error) {
		list, err := s.List(ctx, "")
		if err != nil {
			return nil, err
		}
		out := make([]home.HomeWidget, 0, min(len(list), home.MaxPerSource))
		for _, w := range list {
			if hw, ok := ToHome(w); ok && len(out) < home.MaxPerSource {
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
	for _, a := range widgetdef.Actions(w.Definition.Blocks) {
		if widgetdef.ValidRef(a) {
			out = append(out, a)
		}
	}
	return out
}

func (s *Service) markFailing(ctx context.Context, ws []home.HomeWidget) {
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

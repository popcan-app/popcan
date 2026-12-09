package widgets

import (
	"context"
	"strings"

	"github.com/popcan-app/popcan/internal/home"
)

const HomeSource = "agents"

func ToHome(w Widget) (home.HomeWidget, bool) {
	if w.Hidden || len(w.Blocks) == 0 {
		return home.HomeWidget{}, false
	}
	b := w.Blocks[0]
	body := home.HomeWidgetBody{Kind: b.Kind, Value: b.Value, Unit: b.Unit, Delta: b.Delta, Caption: b.Caption, Text: b.Text, Current: b.Current, Max: b.Max, Values: b.Values}
	if b.Kind == "progress" && body.Caption == "" {
		body.Caption = b.Label
	}
	for _, it := range b.Items {
		body.Items = append(body.Items, home.HomeWidgetItem{ID: it.ID, Title: it.Title, Detail: it.Detail, Value: it.Value, Status: it.Status})
	}
	for _, sc := range b.Shortcuts {
		body.Shortcuts = append(body.Shortcuts, home.HomeWidgetShortcut{ID: sc.ID, Label: sc.Label, Icon: sc.Icon, Accent: sc.Accent, Run: sc.Run})
	}
	for _, sh := range b.Shots {
		body.Shots = append(body.Shots, home.HomeWidgetShot{ID: sh.ID, Label: sh.Label, Failed: sh.Failed, Run: sh.Run})
	}
	body.Action, body.Run = b.Action, b.Run
	skill, _ := strings.CutPrefix(w.Owner, "skill:")
	if skill == w.Owner {
		skill = ""
	}
	return home.HomeWidget{
		ID: w.ID, Title: w.Title, Icon: w.Icon, Accent: w.Accent, Size: w.Size, Tone: w.Tone,
		By: w.Owner, Skill: skill, UpdatedAt: w.UpdatedAt, Body: body,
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

func (s *Service) markFailing(ctx context.Context, ws []home.HomeWidget) {
	if s.health == nil {
		return
	}
	var refs []string
	for _, w := range ws {
		if w.Body.Run != "" {
			refs = append(refs, w.Body.Run)
		}
		for _, sc := range w.Body.Shortcuts {
			refs = append(refs, sc.Run)
		}
	}
	failing := s.health(ctx, refs)
	if len(failing) == 0 {
		return
	}
	for i := range ws {
		ws[i].Body.RunFailing = failing[ws[i].Body.Run]
		for j := range ws[i].Body.Shortcuts {
			ws[i].Body.Shortcuts[j].Failing = failing[ws[i].Body.Shortcuts[j].Run]
		}
	}
}

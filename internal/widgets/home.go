package widgets

import (
	"context"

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
	return home.HomeWidget{
		ID: w.ID, Title: w.Title, Icon: w.Icon, Accent: w.Accent, Size: w.Size, Tone: w.Tone,
		By: w.Owner, UpdatedAt: w.UpdatedAt, Body: body,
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
		return out, nil
	}}
}

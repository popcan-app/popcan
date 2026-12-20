package toolbox

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const maxAdvice = 8

// advised is a widget as it was saved, with what tapAdvice says of it.
type advised struct {
	widgets.Widget
	Advice []string `json:"advice,omitempty"`
}

// tapAdvice names the taps of a widget whose function needs what a tap cannot give, so that the agent that made it
// moves them to a page or gives them fields. It stops nothing.
func (d Deps) tapAdvice(ctx context.Context, face *widgetdef.Face, blocks widgetdef.Blocks) []string {
	if d.Skills == nil {
		return nil
	}
	var out []string
	known := map[string]*skills.Skill{}
	for _, t := range widgetdef.Taps(widgetdef.WidgetDefinition{Face: face, Blocks: blocks}) {
		slug, name, err := skills.ParseRef(t.Action)
		if err != nil {
			continue
		}
		sk, ok := known[slug]
		if !ok {
			if got, err := d.Skills.Get(ctx, slug); err == nil {
				sk = &got
			}
			known[slug] = sk
		}
		if sk == nil {
			continue
		}
		i := slices.IndexFunc(sk.Functions, func(f skills.Function) bool { return f.Name == name })
		if i < 0 {
			continue
		}
		if needs := skills.TapNeeds(sk.Functions[i], t); len(needs) > 0 {
			if a := skills.TapAdvice(t.Action, needs); !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
		if len(out) == maxAdvice {
			break
		}
	}
	return out
}
